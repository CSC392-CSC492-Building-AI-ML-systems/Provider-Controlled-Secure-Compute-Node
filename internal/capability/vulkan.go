package capability

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

// VulkanGPU is a physical AMD or Intel GPU associated with a Linux DRM render node.
type VulkanGPU struct {
	dashboard.GPU
	DriverVersion string
	Access        VulkanDeviceAccess
}

// VulkanDeviceAccess records how a detected GPU render node can be opened.
type VulkanDeviceAccess int

const (
	VulkanProviderAccess VulkanDeviceAccess = 1 << iota
	VulkanGroupAccess
	VulkanPublicAccess
)

// SelectVulkanGPU selects the first GPU the configured container identity can
// access. The caller passes the returned keepGroups flag to rootless Podman.
func SelectVulkanGPU(gpus []VulkanGPU, selected, ociRuntime string, useProviderUID bool) (VulkanGPU, bool, error) {
	var accessErr error
	for _, gpu := range gpus {
		if selected != "" && gpu.RenderNode != selected {
			continue
		}
		keepGroups, err := gpu.accessFlags(ociRuntime, useProviderUID)
		if err == nil {
			return gpu, keepGroups, nil
		}
		accessErr = err
	}
	if accessErr == nil {
		if selected != "" {
			accessErr = fmt.Errorf("no AMD/Intel Vulkan GPU matched %s", selected)
		} else {
			accessErr = errors.New("no AMD/Intel Vulkan GPU detected")
		}
	}
	return VulkanGPU{}, false, accessErr
}

func (gpu VulkanGPU) accessFlags(ociRuntime string, useProviderUID bool) (bool, error) {
	switch {
	case gpu.Access&VulkanPublicAccess != 0:
		return false, nil
	case gpu.Access&VulkanGroupAccess != 0 && ociRuntime == "crun":
		return true, nil
	case useProviderUID && gpu.Access&VulkanProviderAccess != 0:
		return false, nil
	case gpu.Access&VulkanGroupAccess != 0:
		return false, fmt.Errorf("%s uses group access; configure crun for rootless Podman", gpu.RenderNode)
	default:
		return false, fmt.Errorf("%s requires device group access or -job-vulkan-use-provider-uid for a per-user ACL", gpu.RenderNode)
	}
}

// DiscoverVulkan finds AMD and Intel GPUs supported by the host's Vulkan driver.
func DiscoverVulkan(ctx context.Context) ([]VulkanGPU, error) {
	nodes, err := renderNodes(os.DirFS("/"))
	if err != nil || len(nodes) == 0 {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "vulkaninfo", "--text").Output()
	if err != nil {
		return nil, fmt.Errorf("inspect AMD/Intel GPUs (install vulkan-tools and check render-node access): %w", err)
	}
	gpus, err := parseVulkanInfo(output, nodes)
	if err == nil && len(gpus) == 0 {
		err = errors.New("vulkaninfo found no AMD/Intel GPU matching a DRM render node")
	}
	return gpus, err
}

type drmNode struct {
	device   string
	vendor   string
	pciBusID string
	access   VulkanDeviceAccess
}

func renderNodes(fsys fs.FS) (map[string]drmNode, error) {
	const drm = "sys/class/drm"
	entries, err := fs.ReadDir(fsys, drm)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list DRM render nodes: %w", err)
	}
	groups, err := os.Getgroups()
	if err != nil {
		return nil, fmt.Errorf("read provider supplementary groups: %w", err)
	}
	nodes := make(map[string]drmNode)
	for _, entry := range entries {
		minor, isRender := strings.CutPrefix(entry.Name(), "renderD")
		if _, err := strconv.ParseUint(minor, 10, 32); !isRender || err != nil {
			continue
		}
		dir := path.Join(drm, entry.Name())
		vendor, _ := fs.ReadFile(fsys, path.Join(dir, "device/vendor"))
		id := strings.TrimSpace(string(vendor))
		if id != "0x1002" && id != "0x8086" {
			continue
		}
		dev := path.Join("dev/dri", entry.Name())
		info, err := fs.Stat(fsys, dev)
		if err != nil || info.Mode()&fs.ModeCharDevice == 0 {
			continue
		}
		number, err := fs.ReadFile(fsys, path.Join(dir, "dev"))
		if err == nil {
			uevent, _ := fs.ReadFile(fsys, path.Join(dir, "device/uevent"))
			var pciBusID string
			for _, line := range strings.Split(string(uevent), "\n") {
				if slot, ok := strings.CutPrefix(line, "PCI_SLOT_NAME="); ok {
					pciBusID = slot
					break
				}
			}
			nodes[strings.TrimSpace(string(number))] = drmNode{
				device: "/" + dev, vendor: id, pciBusID: pciBusID,
				access: vulkanDeviceAccess("/"+dev, info, groups),
			}
		}
	}
	return nodes, nil
}

// vulkaninfo --text reports a device-local heap and DRM major/minor per GPU.
// Match both the device numbers and vendor against sysfs to exclude software
// Vulkan implementations and avoid passing the wrong render node on mixed hosts.
func parseVulkanInfo(output []byte, nodes map[string]drmNode) ([]VulkanGPU, error) {
	var gpus []VulkanGPU
	var gpu VulkanGPU
	var major, minor, vendor string
	var inHeaps bool
	var heapSize, localSize uint64
	seen := make(map[string]bool)
	addGPU := func() {
		number := major + ":" + minor
		node, ok := nodes[number]
		if !ok || node.vendor != vendor || gpu.Name == "" || gpu.UUID == "" ||
			gpu.DriverVersion == "" || localSize < 1<<20 || seen[number] {
			return
		}
		seen[number] = true
		gpu.RenderNode = node.device
		gpu.Access = node.access
		gpu.PCIBusID = node.pciBusID
		gpu.VRAMTotalMB = int(localSize >> 20)
		gpu.Index = len(gpus)
		gpus = append(gpus, gpu)
	}

	scanner := bufio.NewScanner(bytes.NewReader(output))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if index, ok := strings.CutPrefix(line, "GPU"); ok && strings.HasSuffix(index, ":") {
			if _, err := strconv.Atoi(strings.TrimSuffix(index, ":")); err == nil {
				addGPU()
				gpu = VulkanGPU{}
				major, minor, vendor = "", "", ""
				inHeaps, heapSize, localSize = false, 0, 0
			}
		}
		switch {
		case strings.HasPrefix(line, "memoryHeaps:"):
			inHeaps = true
		case strings.HasPrefix(line, "memoryTypes:"):
			inHeaps = false
		case inHeaps && strings.HasPrefix(line, "memoryHeaps["):
			heapSize = 0
		case inHeaps && line == "MEMORY_HEAP_DEVICE_LOCAL_BIT":
			localSize = max(localSize, heapSize)
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "vendorID":
			vendor = value
		case "deviceName":
			gpu.Name = value
		case "deviceUUID":
			gpu.UUID = value
		case "driverVersion":
			gpu.DriverVersion, _, _ = strings.Cut(value, " ")
		case "deviceType":
			gpu.MemoryShared = value == "PHYSICAL_DEVICE_TYPE_INTEGRATED_GPU"
		case "renderMajor":
			major = value
		case "renderMinor":
			minor = value
		case "size":
			if inHeaps {
				number, _, _ := strings.Cut(value, " ")
				heapSize, _ = strconv.ParseUint(number, 10, 64)
			}
		}
	}
	addGPU()
	return gpus, scanner.Err()
}
