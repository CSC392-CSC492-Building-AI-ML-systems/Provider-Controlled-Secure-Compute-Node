package jobworkspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
)

func TestNewCreatesPrivateWorkspace(t *testing.T) {
	base := t.TempDir()
	if err := os.Chmod(base, 0o700); err != nil {
		t.Fatal(err)
	}
	workspace, err := New(base)
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Remove()

	for _, path := range []string{workspace.Root(), workspace.InputDir(), workspace.OutputDir()} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.IsDir() {
			t.Fatalf("%s is not a directory", path)
		}
	}
	if got := os.FileMode(mustStat(t, workspace.Root()).Mode()).Perm(); got != 0o700 {
		t.Fatalf("workspace mode = %o, want 700", got)
	}
}

func TestWriteRequestValidatesAndWritesContract(t *testing.T) {
	workspace, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Remove()

	request := lease.InferenceRequest{Prompt: "hello", Options: &lease.InferenceOptions{NumPredict: intPointer(12)}}
	if err := workspace.WriteRequest(request); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(workspace.RequestPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), `"prompt":"hello"`) {
		t.Fatalf("request = %s", contents)
	}
	if mode := mustStat(t, workspace.RequestPath()).Mode().Perm(); mode != 0o644 {
		t.Fatalf("request mode = %o, want 644", mode)
	}
}

func TestWriteRequestRejectsInvalidRequest(t *testing.T) {
	workspace, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Remove()

	for _, request := range []lease.InferenceRequest{
		{},
		{Prompt: strings.Repeat("x", lease.MaxPromptBytes+1)},
		{Prompt: "hello", Options: &lease.InferenceOptions{TopP: floatPointer(0)}},
	} {
		if err := workspace.WriteRequest(request); err == nil {
			t.Fatalf("WriteRequest(%+v) succeeded", request)
		}
	}
	if _, err := os.Stat(workspace.RequestPath()); !os.IsNotExist(err) {
		t.Fatalf("request file exists after rejected requests: %v", err)
	}
}

func TestRemoveIsIdempotent(t *testing.T) {
	workspace, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := workspace.Root()
	if err := workspace.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("workspace still exists: %v", err)
	}
}

func mustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func intPointer(value int) *int           { return &value }
func floatPointer(value float64) *float64 { return &value }

func TestRemoveStaleDeletesLeftoverWorkspaces(t *testing.T) {
	base := t.TempDir()
	first, err := New(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.WriteRequest(lease.InferenceRequest{Prompt: "hello"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first.ResponsePath(), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := New(base)
	if err != nil {
		t.Fatal(err)
	}

	// Things that are not our workspaces must survive the sweep.
	other := filepath.Join(base, "provider-data")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	notDir := filepath.Join(base, "compute-node-job-file")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	link := filepath.Join(base, "compute-node-job-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	removed, err := RemoveStale(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 {
		t.Fatalf("removed = %v, want both workspaces", removed)
	}
	for _, path := range []string{first.Root(), second.Root()} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s still exists: %v", path, err)
		}
	}
	for _, path := range []string{other, notDir, link, target} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("%s was removed: %v", path, err)
		}
	}
}

func TestRemoveStaleWithNothingToRemove(t *testing.T) {
	removed, err := RemoveStale(t.TempDir())
	if err != nil || len(removed) != 0 {
		t.Fatalf("RemoveStale = %v, %v", removed, err)
	}
}
