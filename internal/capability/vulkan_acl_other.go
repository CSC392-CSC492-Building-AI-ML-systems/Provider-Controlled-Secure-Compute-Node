//go:build !linux

package capability

import "io/fs"

func vulkanDeviceAccess(_ string, _ fs.FileInfo, _ []int) VulkanDeviceAccess {
	return 0
}
