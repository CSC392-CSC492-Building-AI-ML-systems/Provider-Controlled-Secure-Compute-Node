package capability

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

// GPUCollector combines CUDA and Vulkan capability discovery. Live NVIDIA
// metrics continue to come from nvidia-smi.
type GPUCollector struct {
	nvidia               *GPUSMICollector
	vulkanUseProviderUID bool
	gpuDevice            string

	discoverVulkan func(context.Context) ([]VulkanGPU, error)
	now            func() time.Time
	mu             sync.Mutex
	vulkanAt       time.Time
	vulkanGPUs     []VulkanGPU
	vulkanErr      error
}

// vulkanCacheTTL bounds how often dashboard polling can spawn vulkaninfo.
// Container launches discover Vulkan GPUs themselves and are never cached.
const vulkanCacheTTL = 30 * time.Second

func NewGPUCollector(gpuDevice string, vulkanUseProviderUID bool) *GPUCollector {
	return &GPUCollector{
		discoverVulkan: DiscoverVulkan,
		now:            time.Now,
		nvidia: NewGPUSMICollector(func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).CombinedOutput()
		}, 0),
		vulkanUseProviderUID: vulkanUseProviderUID,
		gpuDevice:            gpuDevice,
	}
}

func (c *GPUCollector) Capabilities(ctx context.Context) (dashboard.CapabilityReport, error) {
	report, nvidiaErr := c.nvidia.Capabilities(ctx)
	if nvidiaErr != nil {
		report = hostCapabilityReport(ctx)
		if _, err := exec.LookPath("nvidia-smi"); err == nil {
			report.ProbeErrors = append(report.ProbeErrors, dashboard.ProbeError{Probe: "gpu_smi", Error: nvidiaErr.Error()})
		}
	}

	cdi := NVIDIACDIStatus(report.Runtimes.CDI, c.gpuDevice)
	vulkanGPUs, vulkanErr := c.cachedVulkan(ctx)
	if vulkanErr != nil && cdi == CDIUnavailable {
		report.ProbeErrors = append(report.ProbeErrors, dashboard.ProbeError{Probe: "vulkan", Error: vulkanErr.Error()})
	}
	addGPUCapabilities(&report, vulkanGPUs, cdi, c.gpuDevice, c.vulkanUseProviderUID)
	return report, nil
}

// cachedVulkan returns a copy because addGPUCapabilities reorders and edits
// the slice it receives. Results interrupted by cancellation are not cached.
func (c *GPUCollector) cachedVulkan(ctx context.Context) ([]VulkanGPU, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.vulkanAt.IsZero() && c.now().Sub(c.vulkanAt) < vulkanCacheTTL {
		return slices.Clone(c.vulkanGPUs), c.vulkanErr
	}
	gpus, err := c.discoverVulkan(ctx)
	if ctx.Err() != nil {
		return gpus, err
	}
	c.vulkanAt, c.vulkanGPUs, c.vulkanErr = c.now(), slices.Clone(gpus), err
	return gpus, err
}

// Put devices that satisfy the launch policy first without hiding detected
// hardware from the dashboard. The coordinator receives the first usable GPU.
func addGPUCapabilities(report *dashboard.CapabilityReport, vulkanGPUs []VulkanGPU, cdi CDIStatus, selected string, useProviderUID bool) {
	var accessErr error
	nvidiaReady := false
	for i := range report.GPUs {
		gpu := &report.GPUs[i]
		usable := cdi != CDIUnavailable && nvidiaGPUConfigured(*gpu, report.Runtimes.CDI.Devices, cdi, selected)
		gpu.PassthroughUnavailable = !usable
		nvidiaReady = nvidiaReady || usable
	}
	sort.SliceStable(report.GPUs, func(i, j int) bool {
		return !report.GPUs[i].PassthroughUnavailable && report.GPUs[j].PassthroughUnavailable
	})
	for i := range vulkanGPUs {
		gpu := &vulkanGPUs[i]
		_, err := gpu.accessFlags(report.Runtimes.Podman.OCIRuntime, useProviderUID)
		selectedGPU := selected == "" || gpu.RenderNode == selected
		gpu.PassthroughUnavailable = !selectedGPU || err != nil
		if err != nil {
			accessErr = err
		}
	}
	if !nvidiaReady && cdi == CDIAvailable && IsNVIDIACDIDevice(selected) {
		// The engine selects NVIDIA, but no model/memory data was collected
		// for that device. Avoid registering a different GPU in its place.
		accessErr = errors.New("the selected NVIDIA CDI device has no capability data; check nvidia-smi")
		for i := range vulkanGPUs {
			vulkanGPUs[i].PassthroughUnavailable = true
		}
	}
	sort.SliceStable(vulkanGPUs, func(i, j int) bool {
		return !vulkanGPUs[i].PassthroughUnavailable && vulkanGPUs[j].PassthroughUnavailable
	})
	vulkanReady := len(vulkanGPUs) > 0 && !vulkanGPUs[0].PassthroughUnavailable
	if !vulkanReady && !nvidiaReady {
		if accessErr != nil {
			report.ProbeErrors = append(report.ProbeErrors, dashboard.ProbeError{Probe: "gpu_access", Error: accessErr.Error()})
		}
		if selected != "" {
			report.ProbeErrors = append(report.ProbeErrors, dashboard.ProbeError{Probe: "gpu_access", Error: "provider-selected GPU device unavailable: " + selected})
		} else if len(report.GPUs) > 0 {
			report.ProbeErrors = append(report.ProbeErrors, dashboard.ProbeError{Probe: "gpu_access", Error: "no usable NVIDIA CDI device found"})
		}
	}
	nvidiaGPUs := report.GPUs
	vulkanFirst := len(nvidiaGPUs) == 0 || (vulkanReady && (!nvidiaReady || cdi != CDIAvailable))
	report.GPUs = make([]dashboard.GPU, 0, len(nvidiaGPUs)+len(vulkanGPUs))
	if !vulkanFirst {
		report.GPUs = append(report.GPUs, nvidiaGPUs...)
	}
	if vulkanFirst && len(vulkanGPUs) > 0 {
		report.Driver = dashboard.DriverInfo{Version: vulkanGPUs[0].DriverVersion}
	}
	for _, gpu := range vulkanGPUs {
		report.GPUs = append(report.GPUs, gpu.GPU)
	}
	if vulkanFirst {
		report.GPUs = append(report.GPUs, nvidiaGPUs...)
	}
	for i := range report.GPUs {
		report.GPUs[i].Index = i
	}
}

func nvidiaGPUConfigured(gpu dashboard.GPU, devices []string, cdi CDIStatus, selected string) bool {
	index := strconv.Itoa(gpu.Index)
	names := []string{nvidiaCDIPrefix + index, nvidiaCDIPrefix + "gpu" + index, nvidiaCDIPrefix + gpu.UUID}
	if selected != "" {
		return slices.Contains(names, selected)
	}
	if cdi == CDIUnverified {
		return true
	}
	for _, name := range names {
		if slices.Contains(devices, name) {
			return true
		}
	}
	return false
}

func (c *GPUCollector) Metrics(ctx context.Context) (dashboard.Metrics, error) {
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return dashboard.Metrics{CollectedAt: time.Now()}, nil
	}
	return c.nvidia.Metrics(ctx)
}

func hostCapabilityReport(ctx context.Context) dashboard.CapabilityReport {
	report := dashboard.CapabilityReport{SchemaVersion: capabilitySchemaVersion, CollectedAt: time.Now()}
	var runtimeErr, hostErr error
	report.Runtimes, runtimeErr = DetectRuntimes(ctx)
	report.Host, hostErr = DetectHostInfo(os.DirFS("/"))
	if runtimeErr != nil {
		report.ProbeErrors = append(report.ProbeErrors, dashboard.ProbeError{Probe: "runtime_detection", Error: runtimeErr.Error()})
	}
	if hostErr != nil {
		report.ProbeErrors = append(report.ProbeErrors, dashboard.ProbeError{Probe: "host_detection", Error: hostErr.Error()})
	}
	return report
}
