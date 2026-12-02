package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/control"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/jobpush"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/recovery"
)

// fakePodman stands in for rootless Podman. Each container's behaviour is
// fixed when it is created, from $STATE/mode:
//
//	ok    the job exits 0; an Ollama job also writes a valid response.json
//	crash the job exits 137 and writes nothing, like an OOM kill
//	hang  the job runs until its container is removed
//
// Containers are files in $STATE/containers holding the mode and the job's
// output directory, so `ps` and `rm` behave like the real thing.
const fakePodman = `#!/bin/sh
[ "$1" = --remote=false ] || exit 99
shift
S=$PODMAN_E2E_STATE
printf '%s\n' "$*" >> "$S/calls"
for last in "$@"; do :; done
case "$1" in
info) echo true ;;
create)
	name= out=
	for arg in "$@"; do
		case "$arg" in
		--name=*) name=${arg#--name=} ;;
		--volume=*:/job/output:rw) out=${arg#--volume=}; out=${out%:/job/output:rw} ;;
		esac
	done
	printf '%s\n%s\n' "$(cat "$S/mode")" "$out" > "$S/containers/$name" ;;
wait)
	f=$S/containers/$last
	[ -f "$f" ] || { echo 'Error: no such container' >&2; exit 125; }
	out=$(sed -n 2p "$f")
	case $(sed -n 1p "$f") in
	ok)
		[ -z "$out" ] || printf '%s\n' '{"status":"ok","model":"e2e-model","response":"hello from the fake model","processor":"cpu"}' > "$out/response.json"
		echo 0 ;;
	crash) echo 137 ;;
	hang)
		touch "$S/running"
		while [ -f "$f" ]; do sleep 0.05; done
		echo 'Error: no such container' >&2; exit 125 ;;
	esac ;;
ps) ls "$S/containers" ;;
rm) rm -f "$S/containers/$last" ;;
esac
`

const token = "e2e-token-0123456789-abcdefghijklmnop"

var (
	genericDigest = "sha256:" + strings.Repeat("a", 64)
	ollamaDigest  = "sha256:" + strings.Repeat("b", 64)
)

// node is one provider host: its binaries, fake Podman state, and config.
type node struct {
	t          *testing.T
	bin        string
	state      string
	tmp        string // the agent's TMPDIR, where job files go
	socket     string
	config     string
	jobURL     string
	jobAddress string
	agent      *exec.Cmd
	events     string // the current agent's stdout: one JSON lease event per line
	logs       string
}

func TestJobsAndCrashesEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the node binaries")
	}
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh and Unix sockets")
	}
	n := newNode(t)
	n.start()

	t.Run("generic image completes", func(t *testing.T) {
		n.setMode("ok")
		events, err := n.submit("-digest", genericDigest)
		if err != nil {
			t.Fatalf("job-request: %v", err)
		}
		result := resultOf(t, events)
		if result.Outcome != lease.OutcomeCompleted || result.ExitCode == nil || *result.ExitCode != 0 {
			t.Fatalf("result = %+v", result)
		}
		n.expectClean()
	})

	t.Run("ollama prompt completes", func(t *testing.T) {
		n.setMode("ok")
		events, err := n.submit("-prompt", "Say hello", "-num-predict", "16")
		if err != nil {
			t.Fatalf("job-request: %v", err)
		}
		result := resultOf(t, events)
		if result.Outcome != lease.OutcomeCompleted || result.Inference == nil ||
			result.Inference.Response != "hello from the fake model" {
			t.Fatalf("result = %+v", result)
		}
		n.expectClean()
	})

	t.Run("generic container crashes", func(t *testing.T) {
		n.setMode("crash")
		events, err := n.submit("-digest", genericDigest)
		if err == nil {
			t.Fatal("job-request succeeded for a crashed job")
		}
		result := resultOf(t, events)
		if result.Outcome != lease.OutcomeFailed || result.ExitCode == nil || *result.ExitCode != 137 {
			t.Fatalf("result = %+v, want failed with exit code 137", result)
		}
		n.expectClean()
	})

	t.Run("ollama container crashes", func(t *testing.T) {
		n.setMode("crash")
		events, err := n.submit("-prompt", "Say hello")
		if err == nil {
			t.Fatal("job-request succeeded for a crashed job")
		}
		// No response.json was written, so there is no result to trust.
		result := resultOf(t, events)
		if result.Outcome != lease.OutcomeFailed || result.ExitCode != nil || result.Inference != nil {
			t.Fatalf("result = %+v, want failed with no exit code or inference", result)
		}
		n.expectClean()
	})

	t.Run("agent killed during generic job", func(t *testing.T) {
		n.crashDuringJob("-digest", genericDigest)
	})

	t.Run("agent killed during ollama job", func(t *testing.T) {
		n.crashDuringJob("-prompt", "Say hello")
	})

	t.Run("node takes both job types after recovery", func(t *testing.T) {
		n.setMode("ok")
		for _, args := range [][]string{{"-digest", genericDigest}, {"-prompt", "Say hello again"}} {
			events, err := n.submit(args...)
			if err != nil {
				t.Fatalf("job-request %v: %v", args, err)
			}
			if result := resultOf(t, events); result.Outcome != lease.OutcomeCompleted {
				t.Fatalf("result = %+v", result)
			}
		}
		n.expectClean()
	})

	n.stop()
}

// crashDuringJob submits a job that keeps running, SIGKILLs the agent, then
// restarts it and checks that recovery cleaned up and reported the job.
func (n *node) crashDuringJob(args ...string) {
	t := n.t
	n.setMode("hang")
	_ = os.Remove(filepath.Join(n.state, "running"))

	client := n.client(args...)
	stdout, err := client.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	client.Stderr = &stderr
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(stdout)
	if !lines.Scan() {
		t.Fatalf("no decision from the node: %s", stderr.String())
	}
	var accepted jobpush.Event
	if err := json.Unmarshal(lines.Bytes(), &accepted); err != nil || accepted.Type != "accepted" {
		t.Fatalf("decision = %s (%v)", lines.Text(), err)
	}
	n.eventually("job to be running", func() bool {
		_, err := os.Stat(filepath.Join(n.state, "running"))
		return err == nil
	})

	// The job is mid-run and recorded as the active lease.
	journal := filepath.Join(filepath.Dir(n.socket), recovery.JournalFile)
	if contents, err := os.ReadFile(journal); err != nil || !strings.Contains(string(contents), accepted.LeaseID) {
		t.Fatalf("journal = %q, %v; want %s", contents, err, accepted.LeaseID)
	}

	if err := n.agent.Process.Kill(); err != nil { // SIGKILL: no cleanup runs
		t.Fatal(err)
	}
	_ = n.agent.Wait()
	n.agent = nil
	for lines.Scan() {
	}
	if err := client.Wait(); err == nil {
		t.Fatal("job-request succeeded although the node died mid-job")
	}

	// The crash left the container, and for Ollama its job files, behind.
	if left := n.containers(); len(left) != 1 {
		t.Fatalf("containers after the crash = %v, want the orphan", left)
	}
	hadWorkspace := len(n.workspaces()) > 0
	if args[0] == "-prompt" && !hadWorkspace {
		t.Fatal("expected the Ollama job's files to be left behind")
	}

	n.setMode("ok")
	n.start()

	status := n.status()
	if last := status.LastResult; last == nil || last.LeaseID != accepted.LeaseID || last.Outcome != lease.OutcomeFailed {
		t.Fatalf("last result after restart = %+v, want %s failed", last, accepted.LeaseID)
	}
	if status.State != lease.StateIdle {
		t.Fatalf("state after restart = %s", status.State)
	}
	found := false
	for _, event := range n.agentEvents() {
		if event["type"] == "result" && event["lease_id"] == accepted.LeaseID && event["outcome"] == "failed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("restarted agent did not report %s as failed; events:\n%s", accepted.LeaseID, n.read(n.events))
	}
	if _, err := os.Stat(journal); !os.IsNotExist(err) {
		t.Fatalf("journal kept after recovery: %v", err)
	}
	n.expectClean()
	if logs := n.read(n.logs); !strings.Contains(logs, "recovery: removed leftover job container") ||
		(hadWorkspace && !strings.Contains(logs, "recovery: removed leftover job files")) {
		t.Fatalf("recovery logs:\n%s", logs)
	}
}

func newNode(t *testing.T) *node {
	t.Helper()
	bin := t.TempDir()
	for _, command := range []string{"node-agent", "job-request"} {
		build := exec.Command("go", "build", "-o", filepath.Join(bin, command), "./cmd/"+command)
		build.Dir = filepath.Join("..", "..")
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", command, err, output)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "podman"), []byte(fakePodman), 0o700); err != nil {
		t.Fatal(err)
	}

	n := &node{t: t, bin: bin, state: t.TempDir(), tmp: t.TempDir()}
	if err := os.Mkdir(filepath.Join(n.state, "containers"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Unix socket paths are short on macOS, so keep this one near the root.
	socketDir, err := os.MkdirTemp("", "e2e")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(socketDir) })
	n.socket = filepath.Join(socketDir, "agent", "control.sock")

	policy := filepath.Join(n.state, "allowlist.json")
	writeJSON(t, policy, map[string]any{"images": []map[string]string{
		{"digest": genericDigest, "image": "registry.example/team/job"},
		{"digest": ollamaDigest, "image": "registry.example/team/ollama"},
	}})
	n.config = filepath.Join(n.state, "node-config.json")
	writeJSON(t, n.config, map[string]any{"provider_id": "e2e-node", "allowlist": policy})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n.jobAddress = listener.Addr().String()
	listener.Close()
	n.jobURL = "http://" + n.jobAddress
	t.Cleanup(func() {
		if n.agent != nil {
			_ = n.agent.Process.Kill()
			_ = n.agent.Wait()
		}
	})
	return n
}

func (n *node) env() []string {
	return []string{
		"PATH=" + n.bin + ":/bin:/usr/bin",
		"HOME=" + os.Getenv("HOME"),
		"TMPDIR=" + n.tmp,
		"PODMAN_E2E_STATE=" + n.state,
		jobpush.TokenEnv + "=" + token,
	}
}

// start launches node-agent -serve with the requester API and waits until it
// answers on both the control socket and the job port.
func (n *node) start() {
	t := n.t
	t.Helper()
	run := time.Now().UnixNano()
	n.events = filepath.Join(n.state, fmt.Sprintf("events-%d.jsonl", run))
	n.logs = filepath.Join(n.state, fmt.Sprintf("agent-%d.log", run))
	stdout, err := os.Create(n.events)
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := os.Create(n.logs)
	if err != nil {
		t.Fatal(err)
	}
	// Files, not pipes, so a killed agent's leftover children cannot block Wait.
	defer stdout.Close()
	defer stderr.Close()
	n.agent = exec.Command(filepath.Join(n.bin, "node-agent"),
		"-serve", "-config", n.config, "-socket", n.socket,
		"-job-listen", n.jobAddress, "-job-ollama-digest", ollamaDigest)
	n.agent.Env = n.env()
	n.agent.Stdout, n.agent.Stderr = stdout, stderr
	if err := n.agent.Start(); err != nil {
		t.Fatal(err)
	}
	n.eventually("agent to start", func() bool {
		connection, err := net.DialTimeout("tcp", n.jobAddress, time.Second)
		if err != nil {
			return false
		}
		connection.Close()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, err = control.Send(ctx, n.socket, control.Request{Command: control.CommandStatus})
		return err == nil
	})
}

func (n *node) stop() {
	if n.agent == nil {
		return
	}
	_ = n.agent.Process.Signal(os.Interrupt)
	done := make(chan error, 1)
	go func() { done <- n.agent.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			n.t.Errorf("agent exit: %v\n%s", err, n.read(n.logs))
		}
	case <-time.After(30 * time.Second):
		n.t.Error("agent did not stop on interrupt")
		_ = n.agent.Process.Kill()
		<-done
	}
	n.agent = nil
}

func (n *node) client(args ...string) *exec.Cmd {
	client := exec.Command(filepath.Join(n.bin, "job-request"), append([]string{"-url", n.jobURL, "-seconds", "120"}, args...)...)
	client.Env = n.env()
	return client
}

// submit runs job-request to completion and returns the events it printed.
func (n *node) submit(args ...string) ([]jobpush.Event, error) {
	n.t.Helper()
	var stdout, stderr bytes.Buffer
	client := n.client(args...)
	client.Stdout, client.Stderr = &stdout, &stderr
	err := client.Run()
	var events []jobpush.Event
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		if line == "" {
			continue
		}
		var event jobpush.Event
		if jsonErr := json.Unmarshal([]byte(line), &event); jsonErr != nil {
			n.t.Fatalf("job-request printed %q: %v", line, jsonErr)
		}
		events = append(events, event)
	}
	if err != nil {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return events, err
}

func resultOf(t *testing.T, events []jobpush.Event) jobpush.Event {
	t.Helper()
	if len(events) != 2 || events[0].Type != "accepted" || events[1].Type != "result" || events[0].LeaseID != events[1].LeaseID {
		t.Fatalf("events = %+v, want accepted then result for one lease", events)
	}
	return events[1]
}

func (n *node) status() control.Response {
	n.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	response, err := control.Send(ctx, n.socket, control.Request{Command: control.CommandStatus})
	if err != nil {
		n.t.Fatal(err)
	}
	return response
}

// expectClean checks that no container or job files are left and the node is idle.
func (n *node) expectClean() {
	n.t.Helper()
	if left := n.containers(); len(left) != 0 {
		n.t.Fatalf("containers left: %v", left)
	}
	if left := n.workspaces(); len(left) != 0 {
		n.t.Fatalf("job files left: %v", left)
	}
	if state := n.status().State; state != lease.StateIdle {
		n.t.Fatalf("state = %s, want idle", state)
	}
}

func (n *node) containers() []string {
	entries, err := os.ReadDir(filepath.Join(n.state, "containers"))
	if err != nil {
		n.t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func (n *node) workspaces() []string {
	matches, err := filepath.Glob(filepath.Join(n.tmp, "compute-node-job-*"))
	if err != nil {
		n.t.Fatal(err)
	}
	return matches
}

func (n *node) agentEvents() []map[string]any {
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(n.read(n.events)), "\n") {
		var event map[string]any
		if json.Unmarshal([]byte(line), &event) == nil {
			events = append(events, event)
		}
	}
	return events
}

func (n *node) setMode(mode string) {
	if err := os.WriteFile(filepath.Join(n.state, "mode"), []byte(mode), 0o600); err != nil {
		n.t.Fatal(err)
	}
}

func (n *node) read(path string) string {
	contents, _ := os.ReadFile(path)
	return string(contents)
}

func (n *node) eventually(what string, condition func() bool) {
	n.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !condition(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			logs := ""
			if n.logs != "" {
				logs = n.read(n.logs)
			}
			n.t.Fatalf("timed out waiting for %s\nagent log:\n%s", what, logs)
		}
	}
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	contents, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
}
