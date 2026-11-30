package containerengine

import (
	"context"
	"fmt"
	"strings"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

// PrivilegeDroppingProbe verifies that the engine's create isolation flags
// include --cap-drop=ALL and --security-opt=no-new-privileges.
type PrivilegeDroppingProbe struct {
	// Flags returns the isolation flags the engine will pass to podman create.
	// Nil uses BaseIsolationFlags.
	Flags func() []string
}

// ID returns the dashboard catalog id.
func (PrivilegeDroppingProbe) ID() string { return "privilege_dropping" }

// Run checks that required privilege-dropping flags are present.
func (p PrivilegeDroppingProbe) Run(context.Context) dashboard.ProbeResult {
	getFlags := p.Flags
	if getFlags == nil {
		getFlags = BaseIsolationFlags
	}
	flags := getFlags()
	present := make(map[string]struct{}, len(flags))
	for _, flag := range flags {
		present[flag] = struct{}{}
	}
	var missing []string
	for _, want := range RequiredPrivilegeDropFlags() {
		if _, ok := present[want]; !ok {
			missing = append(missing, want)
		}
	}
	if len(missing) > 0 {
		return dashboard.ProbeResult{
			Status:  dashboard.ProbeFail,
			Message: "missing privilege-dropping flag(s): " + strings.Join(missing, ", "),
		}
	}
	return dashboard.ProbeResult{
		Status: dashboard.ProbePass,
		Message: fmt.Sprintf(
			"create isolation includes %s and %s",
			CapDropAll, NoNewPrivileges,
		),
	}
}
