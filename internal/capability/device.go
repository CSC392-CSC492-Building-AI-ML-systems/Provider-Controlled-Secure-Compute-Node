package capability

import (
	"regexp"
	"strings"
)

const nvidiaCDIPrefix = "nvidia.com/gpu="

var (
	nvidiaCDIDevice = regexp.MustCompile(`^nvidia\.com/gpu=[A-Za-z0-9_.:-]+$`)
	drmRenderDevice = regexp.MustCompile(`^/dev/dri/renderD[0-9]+$`)
)

func IsNVIDIACDIDevice(device string) bool {
	return strings.HasPrefix(device, nvidiaCDIPrefix)
}

func ValidGPUDevice(device string) bool {
	return (nvidiaCDIDevice.MatchString(device) && device != nvidiaCDIPrefix+"all") || drmRenderDevice.MatchString(device)
}
