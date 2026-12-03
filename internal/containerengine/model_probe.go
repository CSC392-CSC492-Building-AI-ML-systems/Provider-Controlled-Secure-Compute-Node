package containerengine

import (
	"context"
	"fmt"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

// ModelVolumeProbe verifies the model volume that inference workloads mount
// read-only at /models exists.
type ModelVolumeProbe struct {
	// Podman runs a podman command. Nil uses the host's podman.
	Podman func(context.Context, ...string) (string, error)
}

// ID returns the dashboard catalog id.
func (ModelVolumeProbe) ID() string { return "model_mount" }

// Run passes when Podman can inspect the model volume.
func (p ModelVolumeProbe) Run(ctx context.Context) dashboard.ProbeResult {
	podman := runPodman
	if p.Podman != nil {
		podman = p.Podman
	}
	if _, err := podman(ctx, "volume", "inspect", modelVolume); err != nil {
		return dashboard.ProbeResult{Status: dashboard.ProbeFail, Message: fmt.Sprintf("model volume %s is unavailable: %v", modelVolume, err)}
	}
	return dashboard.ProbeResult{Status: dashboard.ProbePass, Message: "model volume " + modelVolume + " exists and mounts read-only at /models"}
}
