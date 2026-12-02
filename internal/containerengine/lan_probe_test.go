package containerengine

import (
	"context"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

func TestLANIsolationProbe(t *testing.T) {
	if got := (LANIsolationProbe{}).Run(context.Background()).Status; got != dashboard.ProbePass {
		t.Fatalf("default flags: status %q, want pass", got)
	}
	probe := LANIsolationProbe{Flags: func() []string { return []string{"--network=host"} }}
	if got := probe.Run(context.Background()).Status; got != dashboard.ProbeFail {
		t.Fatalf("host network: status %q, want fail", got)
	}
	if id := (LANIsolationProbe{}).ID(); id != "lan_isolation" {
		t.Fatalf("ID = %q", id)
	}
}
