package capability

import (
	"context"
	"errors"
	"net/netip"
	"os/exec"
	"strings"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/dashboard"
)

// OverlayNetworkProbe checks that this node has an overlay (Tailscale or
// Headscale) IPv4 address.
type OverlayNetworkProbe struct {
	// IP returns the `tailscale ip -4` output. Nil runs the tailscale CLI.
	IP func(context.Context) ([]byte, error)
}

// ID returns the dashboard catalog id.
func (OverlayNetworkProbe) ID() string { return "overlay_network" }

// Run passes with an allocated overlay address, warns when the CLI is absent,
// and fails when it is installed but reports no address.
func (p OverlayNetworkProbe) Run(ctx context.Context) dashboard.ProbeResult {
	ip := p.IP
	if ip == nil {
		ip = func(ctx context.Context) ([]byte, error) {
			return exec.CommandContext(ctx, "tailscale", "ip", "-4").Output()
		}
	}
	out, err := ip(ctx)
	if errors.Is(err, exec.ErrNotFound) {
		return dashboard.ProbeResult{Status: dashboard.ProbeWarn, Message: "tailscale CLI not installed"}
	}
	addr, parseErr := netip.ParseAddr(strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]))
	if err != nil || parseErr != nil {
		return dashboard.ProbeResult{Status: dashboard.ProbeFail, Message: "no overlay IPv4 address; is the node joined to the tailnet?"}
	}
	return dashboard.ProbeResult{Status: dashboard.ProbePass, Message: "overlay address " + addr.String()}
}
