package containerengine

import (
	"context"
	"strings"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

func TestPrivilegeDroppingProbePass(t *testing.T) {
	result := (PrivilegeDroppingProbe{}).Run(context.Background())
	if result.Status != dashboard.ProbePass {
		t.Fatalf("status = %q (%s), want pass", result.Status, result.Message)
	}
	if !strings.Contains(result.Message, CapDropAll) || !strings.Contains(result.Message, NoNewPrivileges) {
		t.Fatalf("message = %q", result.Message)
	}
}

func TestPrivilegeDroppingProbeFailMissing(t *testing.T) {
	cases := []struct {
		name  string
		flags []string
		want  string
	}{
		{
			name:  "missing cap-drop",
			flags: []string{NoNewPrivileges, "--network=none"},
			want:  CapDropAll,
		},
		{
			name:  "missing no-new-privileges",
			flags: []string{CapDropAll},
			want:  NoNewPrivileges,
		},
		{
			name:  "missing both",
			flags: []string{"--network=none"},
			want:  CapDropAll,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := (PrivilegeDroppingProbe{Flags: func() []string { return tc.flags }}).Run(context.Background())
			if result.Status != dashboard.ProbeFail {
				t.Fatalf("status = %q, want fail", result.Status)
			}
			if !strings.Contains(result.Message, tc.want) {
				t.Fatalf("message = %q, want mention of %s", result.Message, tc.want)
			}
		})
	}
}

func TestPrivilegeDroppingProbeID(t *testing.T) {
	if id := (PrivilegeDroppingProbe{}).ID(); id != "privilege_dropping" {
		t.Fatalf("ID = %q", id)
	}
}

func TestBaseIsolationFlagsIncludePrivilegeDrop(t *testing.T) {
	flags := BaseIsolationFlags()
	present := map[string]bool{}
	for _, f := range flags {
		present[f] = true
	}
	for _, want := range RequiredPrivilegeDropFlags() {
		if !present[want] {
			t.Errorf("BaseIsolationFlags missing %s", want)
		}
	}
}
