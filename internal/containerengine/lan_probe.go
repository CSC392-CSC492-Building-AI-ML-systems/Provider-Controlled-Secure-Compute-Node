package containerengine

import (
	"context"
	"slices"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

// LANIsolationProbe verifies workloads are created with no network, so they
// cannot reach 192.168.0.0/16, 10.0.0.0/8 or anything else.
type LANIsolationProbe struct {
	// Flags returns the create isolation flags. Nil uses BaseIsolationFlags.
	Flags func() []string
}

// ID returns the dashboard catalog id.
func (LANIsolationProbe) ID() string { return "lan_isolation" }

// Run passes when --network=none is among the create flags.
func (p LANIsolationProbe) Run(context.Context) dashboard.ProbeResult {
	flags := BaseIsolationFlags
	if p.Flags != nil {
		flags = p.Flags
	}
	if !slices.Contains(flags(), "--network=none") {
		return dashboard.ProbeResult{Status: dashboard.ProbeFail, Message: "workload create flags lack --network=none"}
	}
	return dashboard.ProbeResult{Status: dashboard.ProbePass, Message: "workloads run with --network=none (no LAN, overlay or internet access)"}
}
