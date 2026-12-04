package containerengine

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

func TestModelVolumeProbe(t *testing.T) {
	var gotArgs []string
	probe := ModelVolumeProbe{Podman: func(_ context.Context, args ...string) (string, error) {
		gotArgs = args
		return "[]", nil
	}}
	if got := probe.Run(context.Background()).Status; got != dashboard.ProbePass {
		t.Fatalf("volume present: status %q, want pass", got)
	}
	if want := []string{"volume", "inspect", modelVolume}; !slices.Equal(gotArgs, want) {
		t.Fatalf("podman args = %q, want %q", gotArgs, want)
	}
	probe.Podman = func(context.Context, ...string) (string, error) { return "", errors.New("no such volume") }
	if got := probe.Run(context.Background()).Status; got != dashboard.ProbeFail {
		t.Fatalf("volume missing: status %q, want fail", got)
	}
	if id := probe.ID(); id != "model_mount" {
		t.Fatalf("ID = %q", id)
	}
}
