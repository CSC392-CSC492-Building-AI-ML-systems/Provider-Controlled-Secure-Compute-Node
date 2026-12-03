package capability

import (
	"context"
	"errors"
	"os/exec"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

func TestOverlayNetworkProbe(t *testing.T) {
	for name, tc := range map[string]struct {
		out    string
		err    error
		status dashboard.ProbeStatus
	}{
		"address":    {out: "100.64.0.7\n", status: dashboard.ProbePass},
		"not joined": {err: errors.New("exit status 1"), status: dashboard.ProbeFail},
		"garbage":    {out: "not-an-ip", status: dashboard.ProbeFail},
		"no cli":     {err: exec.ErrNotFound, status: dashboard.ProbeWarn},
	} {
		t.Run(name, func(t *testing.T) {
			probe := OverlayNetworkProbe{IP: func(context.Context) ([]byte, error) { return []byte(tc.out), tc.err }}
			if got := probe.Run(context.Background()).Status; got != tc.status {
				t.Fatalf("status %q, want %q", got, tc.status)
			}
		})
	}
	if (OverlayNetworkProbe{}).ID() != "overlay_network" {
		t.Fatal("wrong ID")
	}
}
