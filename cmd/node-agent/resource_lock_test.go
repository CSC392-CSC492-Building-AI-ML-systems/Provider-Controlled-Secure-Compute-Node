package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAcquireAgentResourceLockIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compute-node", "agent.lock")
	first, err := acquireAgentResourceLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	second, err := acquireAgentResourceLock(path)
	if err == nil {
		second.Close()
		t.Fatal("second agent acquired the provider resource lock")
	}
	if !strings.Contains(err.Error(), "another node agent") {
		t.Fatalf("second lock error = %v; want an ownership error", err)
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	third, err := acquireAgentResourceLock(path)
	if err != nil {
		t.Fatalf("lock was not released: %v", err)
	}
	third.Close()
}
