package capability

import (
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

func TestParseVulkanInfoMatchesPhysicalRenderNodes(t *testing.T) {
	nodes := map[string]drmNode{
		"226:128": {device: "/dev/dri/renderD128", vendor: "0x8086", pciBusID: "0000:00:02.0"},
		"226:129": {device: "/dev/dri/renderD129", vendor: "0x1002", pciBusID: "0000:03:00.0"},
	}
	gpus, err := parseVulkanInfo([]byte(`
GPU0:
	deviceName = llvmpipe
	vendorID = 0x10005
	deviceUUID = software
	driverVersion = 10 (100)
	renderMajor = 226
	renderMinor = 128
memoryHeaps: count = 1
	memoryHeaps[0]:
		size = 100663296 (96 MiB)
		MEMORY_HEAP_DEVICE_LOCAL_BIT
memoryTypes: count = 1
GPU1:
	deviceName = AMD Radeon
	vendorID = 0x1002
	deviceUUID = amd
	driverVersion = 25.2.8 (123)
	deviceType = PHYSICAL_DEVICE_TYPE_DISCRETE_GPU
	renderMajor = 226
	renderMinor = 129
memoryHeaps: count = 2
	memoryHeaps[0]:
		size = 8589934592 (8 GiB)
		MEMORY_HEAP_DEVICE_LOCAL_BIT
	memoryHeaps[1]:
		size = 17179869184 (16 GiB)
memoryTypes: count = 2
GPU2:
	deviceName = Intel Iris Xe
	vendorID = 0x8086
	deviceUUID = intel
	driverVersion = 25.1.0 (234)
	deviceType = PHYSICAL_DEVICE_TYPE_INTEGRATED_GPU
	renderMajor = 226
	renderMinor = 128
memoryHeaps: count = 1
	memoryHeaps[0]:
		size = 4294967296 (4 GiB)
		MEMORY_HEAP_DEVICE_LOCAL_BIT
memoryTypes: count = 1
`), nodes)
	if err != nil || len(gpus) != 2 {
		t.Fatalf("parseVulkanInfo = %+v, %v", gpus, err)
	}
	amd, intel := gpus[0], gpus[1]
	if amd.Index != 0 || amd.PCIBusID != "0000:03:00.0" || amd.RenderNode != "/dev/dri/renderD129" ||
		amd.VRAMTotalMB != 8192 || amd.MemoryShared || amd.DriverVersion != "25.2.8" {
		t.Errorf("AMD GPU = %+v", amd)
	}
	if intel.Index != 1 || intel.UUID != "intel" || intel.RenderNode != "/dev/dri/renderD128" ||
		intel.VRAMTotalMB != 4096 || !intel.MemoryShared || intel.DriverVersion != "25.1.0" {
		t.Errorf("Intel GPU = %+v", intel)
	}
}

func TestSelectVulkanGPURejectsEmptyAndUnmatchedLists(t *testing.T) {
	gpu := VulkanGPU{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD128"}, Access: VulkanPublicAccess}
	for _, tc := range []struct {
		name     string
		gpus     []VulkanGPU
		selected string
	}{
		{"no GPUs and no selection", nil, ""},
		{"no GPUs with selection", nil, "/dev/dri/renderD128"},
		{"selection matches no GPU", []VulkanGPU{gpu}, "/dev/dri/renderD129"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selected, _, err := SelectVulkanGPU(tc.gpus, tc.selected, "crun", false)
			if err == nil || selected.RenderNode != "" {
				t.Fatalf("SelectVulkanGPU = %+v, err=%v", selected, err)
			}
		})
	}
}

func TestSelectVulkanGPUForContainerIdentity(t *testing.T) {
	acl := VulkanGPU{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD128"}, Access: VulkanProviderAccess}
	group := VulkanGPU{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD129"}, Access: VulkanGroupAccess}
	public := VulkanGPU{GPU: dashboard.GPU{RenderNode: "/dev/dri/renderD130"}, Access: VulkanPublicAccess}

	for _, tc := range []struct {
		name        string
		gpus        []VulkanGPU
		runtime     string
		providerUID bool
		wantNode    string
		keepGroups  bool
	}{
		{"ACL with default policy", []VulkanGPU{acl}, "crun", false, "", false},
		{"ACL with provider mapping", []VulkanGPU{acl}, "runc", true, acl.RenderNode, false},
		{"group with crun", []VulkanGPU{acl, group}, "crun", false, group.RenderNode, true},
		{"group with runc", []VulkanGPU{group}, "runc", false, "", false},
		{"group-only access with provider mapping allowed", []VulkanGPU{group}, "crun", true, group.RenderNode, true},
		{"group-only access with provider mapping allowed on runc", []VulkanGPU{group}, "runc", true, "", false},
		{"public with runc", []VulkanGPU{group, public}, "runc", false, public.RenderNode, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gpu, keepGroups, err := SelectVulkanGPU(tc.gpus, "", tc.runtime, tc.providerUID)
			if gpu.RenderNode != tc.wantNode || keepGroups != tc.keepGroups || (err != nil) != (tc.wantNode == "") {
				t.Fatalf("SelectVulkanGPU = %q, keepGroups=%t, err=%v", gpu.RenderNode, keepGroups, err)
			}
		})
	}
}
