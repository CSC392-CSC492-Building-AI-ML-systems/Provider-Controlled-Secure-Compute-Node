package capability

import (
	"context"
	"testing"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

func TestVulkanCapabilitiesFollowLaunchPolicy(t *testing.T) {
	for _, useProviderUID := range []bool{false, true} {
		report := dashboard.CapabilityReport{
			Runtimes: dashboard.Runtimes{CDI: dashboard.CDIInfo{Devices: []string{"nvidia.com/gpu=0"}}, Podman: dashboard.PodmanInfo{Installed: true, Rootless: true, OCIRuntime: "crun"}},
		}
		gpus := []VulkanGPU{
			{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD128"}, DriverVersion: "1", Access: VulkanProviderAccess},
			{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD129"}, DriverVersion: "2", Access: VulkanGroupAccess},
		}
		device, _, err := SelectVulkanGPU(gpus, "", "crun", useProviderUID)
		if err != nil {
			t.Fatal(err)
		}
		addGPUCapabilities(&report, gpus, CDIUnavailable, "", useProviderUID)
		first := report.GPUs[0]
		if first.RenderNode != device.RenderNode || report.Driver.Version != device.DriverVersion ||
			first.PassthroughUnavailable || report.GPUs[1].PassthroughUnavailable == useProviderUID {
			t.Fatalf("Vulkan capability ordering with useProviderUID=%t: %+v", useProviderUID, report)
		}
	}
}

func TestNVIDIACapabilitiesRequireAUsableCDIPath(t *testing.T) {
	for _, tc := range []struct {
		name              string
		cdi               CDIStatus
		nvidiaUnavailable bool
		firstGPU          string
	}{
		{"missing CDI", CDIUnavailable, true, "Intel GPU"},
		{"unverified CDI", CDIUnverified, false, "Intel GPU"},
		{"confirmed CDI", CDIAvailable, false, "NVIDIA GPU"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := dashboard.CapabilityReport{
				GPUs:     []dashboard.GPU{{Name: "NVIDIA GPU"}},
				Driver:   dashboard.DriverInfo{Version: "560"},
				Runtimes: dashboard.Runtimes{CDI: dashboard.CDIInfo{Devices: []string{"nvidia.com/gpu=0"}}, Podman: dashboard.PodmanInfo{Installed: true, Rootless: true, OCIRuntime: "crun"}},
			}
			addGPUCapabilities(&report, []VulkanGPU{
				{GPU: dashboard.GPU{Name: "Intel GPU", RenderNode: "/dev/dri/renderD128"}, DriverVersion: "25", Access: VulkanGroupAccess},
			}, tc.cdi, "", false)
			if report.GPUs[0].Name != tc.firstGPU || report.GPUs[0].PassthroughUnavailable {
				t.Fatalf("unexpected first GPU: %+v", report.GPUs)
			}
			for _, gpu := range report.GPUs {
				if gpu.Name == "NVIDIA GPU" && gpu.PassthroughUnavailable != tc.nvidiaUnavailable {
					t.Errorf("NVIDIA GPU = %+v", gpu)
				}
			}
		})
	}
}

func TestGPUCapabilitiesMarkAllDevicesUnavailableWithoutAccess(t *testing.T) {
	report := dashboard.CapabilityReport{GPUs: []dashboard.GPU{{Name: "NVIDIA GPU"}}}
	addGPUCapabilities(&report, []VulkanGPU{
		{GPU: dashboard.GPU{Name: "Intel GPU", RenderNode: "/dev/dri/renderD128"}, Access: VulkanProviderAccess},
	}, CDIUnavailable, "", false)
	for _, gpu := range report.GPUs {
		if !gpu.PassthroughUnavailable {
			t.Errorf("GPU without an available launch path: %+v", gpu)
		}
	}
}

func TestGPUCapabilitiesFollowAnExplicitProviderSelection(t *testing.T) {
	report := dashboard.CapabilityReport{
		GPUs:     []dashboard.GPU{{Index: 0, Name: "NVIDIA GPU"}},
		Runtimes: dashboard.Runtimes{Podman: dashboard.PodmanInfo{OCIRuntime: "crun"}},
	}
	addGPUCapabilities(&report, []VulkanGPU{
		{GPU: dashboard.GPU{Name: "Intel GPU", RenderNode: "/dev/dri/renderD128"}, Access: VulkanGroupAccess},
		{GPU: dashboard.GPU{Name: "AMD GPU", RenderNode: "/dev/dri/renderD129"}, Access: VulkanGroupAccess},
	}, CDIUnavailable, "/dev/dri/renderD129", false)
	if report.GPUs[0].Name != "AMD GPU" || report.GPUs[0].PassthroughUnavailable {
		t.Fatalf("selected GPU = %+v", report.GPUs)
	}
	for _, gpu := range report.GPUs[1:] {
		if !gpu.PassthroughUnavailable {
			t.Errorf("unselected GPU still available: %+v", gpu)
		}
	}
}

func TestNVIDIALegacyCDIAliasSelectsTheMatchingGPU(t *testing.T) {
	report := dashboard.CapabilityReport{
		GPUs: []dashboard.GPU{
			{Index: 0, Name: "other NVIDIA device"},
			{Index: 1, Name: "selected NVIDIA device"},
		},
		Runtimes: dashboard.Runtimes{CDI: dashboard.CDIInfo{Devices: []string{"nvidia.com/gpu=gpu1"}}},
	}
	addGPUCapabilities(&report, nil, CDIAvailable, "nvidia.com/gpu=gpu1", false)
	if report.GPUs[0].Name != "selected NVIDIA device" || report.GPUs[0].PassthroughUnavailable ||
		!report.GPUs[1].PassthroughUnavailable {
		t.Fatalf("capabilities for legacy NVIDIA device alias: %+v", report.GPUs)
	}
}

func TestGPUCollectorCachesVulkanDiscovery(t *testing.T) {
	now := time.Unix(1000, 0)
	calls := 0
	collector := &GPUCollector{
		now: func() time.Time { return now },
		discoverVulkan: func(context.Context) ([]VulkanGPU, error) {
			calls++
			return []VulkanGPU{{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD128"}}}, nil
		},
	}

	first, err := collector.cachedVulkan(context.Background())
	if err != nil || len(first) != 1 {
		t.Fatalf("first discovery = %+v, %v", first, err)
	}
	first[0].PassthroughUnavailable = true
	second, _ := collector.cachedVulkan(context.Background())
	if calls != 1 || second[0].PassthroughUnavailable {
		t.Fatalf("within TTL: calls=%d, cached copy was mutated=%t", calls, second[0].PassthroughUnavailable)
	}

	now = now.Add(vulkanCacheTTL)
	if _, _ = collector.cachedVulkan(context.Background()); calls != 2 {
		t.Fatalf("after TTL: calls=%d, want 2", calls)
	}
}

func TestGPUCollectorDoesNotCacheCancelledVulkanDiscovery(t *testing.T) {
	calls := 0
	collector := &GPUCollector{
		now: time.Now,
		discoverVulkan: func(ctx context.Context) ([]VulkanGPU, error) {
			calls++
			return nil, ctx.Err()
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = collector.cachedVulkan(ctx)
	_, _ = collector.cachedVulkan(context.Background())
	if calls != 2 {
		t.Fatalf("cancelled result was cached: calls=%d", calls)
	}
}
