package capability

import (
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

func TestCDIStatusHonorsTheExactSelectedDevice(t *testing.T) {
	info := dashboard.CDIInfo{Available: true, Devices: []string{"nvidia.com/gpu=0", "nvidia.com/gpu=all"}}
	if result := NVIDIACDIStatus(info, "nvidia.com/gpu=0"); result != CDIAvailable {
		t.Fatalf("toolkit-confirmed selector unavailable: %v", result)
	}
	for _, device := range []string{"nvidia.com/gpu=1", "nvidia.com/gpu=all", "/dev/dri/renderD128"} {
		if result := NVIDIACDIStatus(info, device); result != CDIUnavailable {
			t.Errorf("unavailable selector %q was accepted: %v", device, result)
		}
	}
}
