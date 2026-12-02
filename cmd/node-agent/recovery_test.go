package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/config"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/containerengine"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/control"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/recovery"
)

// realStartupSweeps is the production sweep, kept for the recovery test.
var realStartupSweeps = startupSweeps

// TestMain keeps serve tests away from the host's real job containers and
// job files. TestServeRecoversFromUncleanExit restores the real sweeps.
func TestMain(m *testing.M) {
	startupSweeps = func(*containerengine.Engine) recovery.Startup { return recovery.Startup{} }
	os.Exit(m.Run())
}

// fakeRecoveryPodman lists one leftover job container and one provider
// container, and logs every call. Jobs exit 0 at once.
const fakeRecoveryPodman = `#!/bin/sh
[ "$1" = '--remote=false' ] || exit 99
shift
printf '%s\n' "$*" >> "$PODMAN_TEST_DIR/calls"
case "$1" in
info) echo true;;
ps) printf 'compute-node-%s\ncompute-node-dashboard\n' "$PODMAN_TEST_ORPHAN";;
wait) echo 0;;
esac
`

func TestServeRecoversFromUncleanExit(t *testing.T) {
	sweeps := startupSweeps
	startupSweeps = realStartupSweeps
	defer func() { startupSweeps = sweeps }()

	// Keep the socket path short (macOS limit) before moving TMPDIR.
	socketDir, err := os.MkdirTemp("", "na")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(socketDir)
	socket := filepath.Join(socketDir, "agent", "control.sock")

	dir := t.TempDir()
	digest := "sha256:" + strings.Repeat("a", 64)
	policy := filepath.Join(dir, "allowlist.json")
	if err := os.WriteFile(policy, []byte(`{"images":[{"digest":"`+digest+`","image":"registry.example/team/job"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "podman"), []byte(fakeRecoveryPodman), 0o700); err != nil {
		t.Fatal(err)
	}
	orphan := strings.Repeat("ab", 16)
	t.Setenv("PATH", dir+":/bin:/usr/bin")
	t.Setenv("PODMAN_TEST_DIR", dir)
	t.Setenv("PODMAN_TEST_ORPHAN", orphan)

	// The previous agent died mid-job: its job files and journal remain.
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	leftover := filepath.Join(tmp, "compute-node-job-123", "output")
	if err := os.MkdirAll(leftover, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leftover, "response.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	journalPath := filepath.Join(filepath.Dir(socket), recovery.JournalFile)
	if err := os.WriteFile(journalPath, []byte(`{"lease_id":"local-crashed","accepted_at":"2026-12-01T00:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var events, logs bytes.Buffer
	served := make(chan error, 1)
	go func() {
		served <- serve(ctx, config.Config{AllowlistPath: policy}, socket, &events, nil, log.New(&logs, "", 0), serveOptions{})
	}()
	status := func() (control.Response, error) {
		requestCtx, requestCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer requestCancel()
		return control.Send(requestCtx, socket, control.Request{Command: control.CommandStatus})
	}
	var response control.Response
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if response, err = status(); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent did not start: %v\n%s", err, logs.String())
		}
	}

	// Recovery finished before the agent took commands.
	if last := response.LastResult; last == nil || last.LeaseID != "local-crashed" || last.Outcome != lease.OutcomeFailed {
		t.Fatalf("last result = %+v, want the interrupted lease failed", last)
	}
	if response.State != lease.StateIdle {
		t.Fatalf("state = %s, want idle", response.State)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if !strings.Contains(string(calls), "rm --force --ignore --time=0 -- compute-node-"+orphan) {
		t.Fatalf("leftover container not removed; podman calls:\n%s", calls)
	}
	if strings.Contains(string(calls), "compute-node-dashboard") {
		t.Fatalf("removed a provider container; podman calls:\n%s", calls)
	}
	if _, err := os.Stat(filepath.Dir(leftover)); !os.IsNotExist(err) {
		t.Fatalf("leftover job files kept: %v", err)
	}
	if _, err := os.Stat(journalPath); !os.IsNotExist(err) {
		t.Fatalf("journal kept after reporting: %v", err)
	}
	if !strings.Contains(events.String(), `"lease_id":"local-crashed","outcome":"failed"`) {
		t.Fatalf("events:\n%s", events.String())
	}

	// The node then runs a job normally, and the journal clears behind it.
	requestCtx, requestCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer requestCancel()
	started, err := control.Send(requestCtx, socket, control.Request{Command: control.CommandRun, Digest: digest})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		response, err := status()
		if err == nil && response.LastResult != nil && response.LastResult.LeaseID == started.LeaseID {
			if response.LastResult.Outcome != lease.OutcomeCompleted {
				t.Fatalf("job result = %+v", response.LastResult)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish: %v", err)
		}
	}
	if _, err := os.Stat(journalPath); !os.IsNotExist(err) {
		t.Fatalf("journal kept after a finished job: %v", err)
	}

	cancel()
	if err := <-served; err != nil {
		t.Fatalf("serve returned unexpected error: %v", err)
	}
}

func TestServeRefusesToStartWithStuckContainer(t *testing.T) {
	sweeps := startupSweeps
	startupSweeps = func(*containerengine.Engine) recovery.Startup {
		return recovery.Startup{RemoveContainers: func(context.Context) ([]string, error) {
			return nil, io.ErrUnexpectedEOF
		}}
	}
	defer func() { startupSweeps = sweeps }()

	dir := t.TempDir()
	policy := filepath.Join(dir, "allowlist.json")
	if err := os.WriteFile(policy, []byte(`{"images":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	socketDir, err := os.MkdirTemp("", "na")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(socketDir)
	err = serve(context.Background(), config.Config{AllowlistPath: policy}, filepath.Join(socketDir, "control.sock"), io.Discard, nil, log.New(io.Discard, "", 0), serveOptions{})
	if err == nil || !strings.Contains(err.Error(), "podman rm --force") {
		t.Fatalf("serve() = %v, want a refusal naming the fix", err)
	}
}
