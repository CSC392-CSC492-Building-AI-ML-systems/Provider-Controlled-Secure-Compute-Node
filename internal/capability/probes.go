/*
Prompts:
	Implement probes.go according to the description

*/

package capability

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

const modelCachePath = "var/cache/models"

// CapabilityReportCollector collects the capability report used by the
// capability-discovery probe.
type CapabilityReportCollector func(context.Context) (dashboard.CapabilityReport, error)

// RuntimeDetector detects the Podman and CDI runtimes for the host.
type RuntimeDetector func(context.Context) (dashboard.Runtimes, error)

// CapabilityDiscoveryProbe passes when capability collection completes without
// returning errors or reporting individual probe errors.
type CapabilityDiscoveryProbe struct {
	Collect CapabilityReportCollector
}

// ID returns the stable identifier for the capability-discovery probe.
func (CapabilityDiscoveryProbe) ID() string { return "capability_discovery" }

// Run collects the capability report and fails if collection or any probe failed.
func (p CapabilityDiscoveryProbe) Run(ctx context.Context) dashboard.ProbeResult {
	if p.Collect == nil {
		return dashboard.ProbeResult{
			Status:  dashboard.ProbeFail,
			Message: "capability report collector is not configured",
		}
	}

	report, err := p.Collect(ctx)
	if err != nil {
		return dashboard.ProbeResult{
			Status:  dashboard.ProbeFail,
			Message: fmt.Sprintf("capability report collection failed: %v", err),
		}
	}
	if len(report.ProbeErrors) > 0 {
		messages := make([]string, 0, len(report.ProbeErrors))
		for _, probeErr := range report.ProbeErrors {
			messages = append(messages, fmt.Sprintf("%s: %s", probeErr.Probe, probeErr.Error))
		}
		return dashboard.ProbeResult{
			Status:  dashboard.ProbeFail,
			Message: "capability report contains errors: " + strings.Join(messages, "; "),
		}
	}
	return dashboard.ProbeResult{
		Status:  dashboard.ProbePass,
		Message: fmt.Sprintf("capability report collected successfully; %d GPU(s) detected", len(report.GPUs)),
	}
}

// RootlessPodmanCDIProbe passes only when Podman is installed and rootless and
// CDI or an AMD/Intel Vulkan render node is detected.
type RootlessPodmanCDIProbe struct {
	DetectRuntimes       RuntimeDetector
	VulkanUseProviderUID bool
	GPUDevice            string
	discoverVulkan       func(context.Context) ([]VulkanGPU, error)
}

// ID returns the stable identifier for the rootless Podman/CDI probe.
func (RootlessPodmanCDIProbe) ID() string { return "rootless_podman_cdi" }

// Run checks runtime prerequisites for GPU passthrough.
func (p RootlessPodmanCDIProbe) Run(ctx context.Context) dashboard.ProbeResult {
	detect := p.DetectRuntimes
	if detect == nil {
		detect = DetectRuntimes
	}
	runtimes, runtimeErr := detect(ctx)
	if !runtimes.Podman.Installed {
		message := "Podman not installed"
		if runtimeErr != nil {
			message = fmt.Sprintf("runtime detection failed: %v", runtimeErr)
		}
		return dashboard.ProbeResult{Status: dashboard.ProbeFail, Message: message}
	}
	if !runtimes.Podman.Rootless {
		return dashboard.ProbeResult{
			Status:  dashboard.ProbeFail,
			Message: "Podman is installed but is not running rootless",
		}
	}
	cdi := NVIDIACDIStatus(runtimes.CDI, p.GPUDevice)
	if cdi == CDIAvailable {
		return dashboard.ProbeResult{
			Status:  dashboard.ProbePass,
			Message: fmt.Sprintf("Podman %s is rootless and NVIDIA CDI is available", runtimes.Podman.Version),
		}
	}
	if IsNVIDIACDIDevice(p.GPUDevice) && cdi == CDIUnavailable {
		return dashboard.ProbeResult{Status: dashboard.ProbeFail, Message: "provider-selected NVIDIA CDI device unavailable: " + p.GPUDevice}
	}
	if IsNVIDIACDIDevice(p.GPUDevice) && cdi == CDIUnverified {
		return dashboard.ProbeResult{Status: dashboard.ProbeWarn, Message: "use nvidia-ctk cdi list to verify " + p.GPUDevice}
	}
	discover := p.discoverVulkan
	if discover == nil {
		discover = DiscoverVulkan
	}
	gpus, vulkanErr := discover(ctx)
	gpu, _, accessErr := SelectVulkanGPU(gpus, p.GPUDevice, runtimes.Podman.OCIRuntime, p.VulkanUseProviderUID)
	if vulkanErr == nil && gpu.RenderNode != "" {
		return dashboard.ProbeResult{
			Status:  dashboard.ProbePass,
			Message: fmt.Sprintf("Podman %s is rootless and Vulkan found %s", runtimes.Podman.Version, gpu.RenderNode),
		}
	}
	if cdi == CDIUnverified {
		return dashboard.ProbeResult{
			Status:  dashboard.ProbeWarn,
			Message: "NVIDIA device and a CDI spec found. Use nvidia-ctk cdi list to verify a single NVIDIA GPU.",
		}
	}
	if err := errors.Join(runtimeErr, vulkanErr, accessErr); err != nil {
		return dashboard.ProbeResult{Status: dashboard.ProbeFail, Message: err.Error()}
	}
	return dashboard.ProbeResult{Status: dashboard.ProbeFail, Message: "no NVIDIA CDI device or AMD/Intel Vulkan render node found"}
}

// ModelMountProbe passes when /var/cache/models exists as a readable directory.
// Its filesystem can be replaced to test the check without using the host.
type ModelMountProbe struct {
	FS fs.FS
}

// ID returns the stable identifier for the model-mount probe.
func (ModelMountProbe) ID() string { return "model_mount" }

// Run checks that the model cache path exists and can be read as a directory.
func (p ModelMountProbe) Run(context.Context) dashboard.ProbeResult {
	fsys := p.FS
	if fsys == nil {
		fsys = os.DirFS("/")
	}
	_, err := fs.ReadDir(fsys, modelCachePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return dashboard.ProbeResult{
				Status:  dashboard.ProbeFail,
				Message: "/var/cache/models does not exist",
			}
		}
		return dashboard.ProbeResult{
			Status:  dashboard.ProbeFail,
			Message: fmt.Sprintf("/var/cache/models is not readable: %v", err),
		}
	}
	return dashboard.ProbeResult{
		Status:  dashboard.ProbePass,
		Message: "/var/cache/models exists and is readable",
	}
}
