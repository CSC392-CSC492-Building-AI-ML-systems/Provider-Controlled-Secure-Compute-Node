package capability

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

// GPUCollector combines CUDA and Vulkan capability discovery. Live NVIDIA
// metrics continue to come from nvidia-smi.
type GPUCollector struct {
	nvidia *GPUSMICollector
}

func NewGPUCollector() *GPUCollector {
	return &GPUCollector{nvidia: NewGPUSMICollector(func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}, 0)}
}

func (c *GPUCollector) Capabilities(ctx context.Context) (dashboard.CapabilityReport, error) {
	report, nvidiaErr := c.nvidia.Capabilities(ctx)
	if nvidiaErr != nil {
		report = hostCapabilityReport(ctx)
		if _, err := exec.LookPath("nvidia-smi"); err == nil {
			report.ProbeErrors = append(report.ProbeErrors, dashboard.ProbeError{Probe: "gpu_smi", Error: nvidiaErr.Error()})
		}
	}

	vulkanGPUs, vulkanErr := DiscoverVulkan(ctx)
	if vulkanErr != nil {
		report.ProbeErrors = append(report.ProbeErrors, dashboard.ProbeError{Probe: "vulkan", Error: vulkanErr.Error()})
	}
	if len(vulkanGPUs) == 0 {
		return report, nil
	}
	vulkanFirst := len(report.GPUs) == 0 || NVIDIACDIStatus(report.Runtimes.CDI) != CDIAvailable
	if vulkanFirst {
		report.Driver = dashboard.DriverInfo{Version: vulkanGPUs[0].DriverVersion}
	}
	nvidiaGPUs := report.GPUs
	report.GPUs = make([]dashboard.GPU, 0, len(nvidiaGPUs)+len(vulkanGPUs))
	if !vulkanFirst {
		report.GPUs = append(report.GPUs, nvidiaGPUs...)
	}
	next := 0
	for _, gpu := range report.GPUs {
		next = max(next, gpu.Index+1)
	}
	for _, gpu := range vulkanGPUs {
		gpu.Index = next
		next++
		report.GPUs = append(report.GPUs, gpu.GPU)
	}
	if vulkanFirst {
		for _, gpu := range nvidiaGPUs {
			gpu.Index = len(report.GPUs)
			report.GPUs = append(report.GPUs, gpu)
		}
	}
	return report, nil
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
