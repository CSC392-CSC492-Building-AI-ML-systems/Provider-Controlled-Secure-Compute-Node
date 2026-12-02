package capability

import (
	"context"
	"errors"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

func TestGPUProbeRequiresSupportedDevice(t *testing.T) {
	probe := RootlessPodmanCDIProbe{
		DetectRuntimes: func(context.Context) (dashboard.Runtimes, error) {
			return dashboard.Runtimes{
				Podman: dashboard.PodmanInfo{Installed: true, Rootless: true, Version: "5"},
				CDI:    dashboard.CDIInfo{Available: true, Devices: []string{"example.com/other=device"}},
			}, nil
		},
		discoverVulkan: func(context.Context) ([]VulkanGPU, error) {
			return nil, nil
		},
	}
	if got := probe.Run(context.Background()); got.Status != dashboard.ProbeFail {
		t.Errorf("unrelated CDI device passed GPU probe: %+v", got)
	}
	detect := probe.DetectRuntimes
	probe.DetectRuntimes = func(ctx context.Context) (dashboard.Runtimes, error) {
		runtimes, _ := detect(ctx)
		return runtimes, errors.New("NVIDIA toolkit unavailable")
	}
	probe.discoverVulkan = func(context.Context) ([]VulkanGPU, error) {
		return []VulkanGPU{{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD128"}, Access: VulkanProviderAccess}}, nil
	}
	if got := probe.Run(context.Background()); got.Status != dashboard.ProbeFail {
		t.Errorf("per-user-only render access passed without UID opt-in: %+v", got)
	}
	probe.VulkanUseProviderUID = true
	if got := probe.Run(context.Background()); got.Status != dashboard.ProbePass {
		t.Errorf("Vulkan per-user ACL mode failed after CDI error: %+v", got)
	}
}
