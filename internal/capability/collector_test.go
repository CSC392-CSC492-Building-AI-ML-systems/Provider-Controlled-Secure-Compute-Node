package capability

import (
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

func TestVulkanCapabilitiesFollowLaunchPolicy(t *testing.T) {
	for _, useProviderUID := range []bool{false, true} {
		report := dashboard.CapabilityReport{
			Runtimes: dashboard.Runtimes{Podman: dashboard.PodmanInfo{Installed: true, Rootless: true, OCIRuntime: "crun"}},
		}
		gpus := []VulkanGPU{
			{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD128"}, DriverVersion: "1", Access: VulkanProviderAccess},
			{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD129"}, DriverVersion: "2", Access: VulkanGroupAccess},
		}
		device, _, err := SelectVulkanGPU(gpus, "crun", useProviderUID)
		if err != nil {
			t.Fatal(err)
		}
		addVulkanCapabilities(&report, gpus, useProviderUID)
		first := report.GPUs[0]
		if first.RenderNode != device.RenderNode || report.Driver.Version != device.DriverVersion ||
			first.PassthroughUnavailable || report.GPUs[1].PassthroughUnavailable == useProviderUID {
			t.Fatalf("Vulkan capability ordering with useProviderUID=%t: %+v", useProviderUID, report)
		}
	}
}
