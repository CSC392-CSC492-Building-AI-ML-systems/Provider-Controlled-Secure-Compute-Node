package capability

import "testing"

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
