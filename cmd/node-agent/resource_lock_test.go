package main

import (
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
	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/recovery"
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

func TestIssue2LockIsIndependentOfSocketPath(t *testing.T) {
	firstPath, err := agentResourceLockPath()
	if err != nil {
		t.Fatal(err)
	}
	secondPath, err := agentResourceLockPath()
	if err != nil {
		t.Fatal(err)
	}
	if firstPath != secondPath {
		t.Fatalf("lock paths differ: %q and %q", firstPath, secondPath)
	}

	first, err := acquireAgentResourceLock(firstPath)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if second, err := acquireAgentResourceLock(secondPath); err == nil {
		second.Close()
		t.Fatal("second socket path acquired the shared provider lock")
	}
}

func TestIssue2SecondAgentCannotSweepWithDifferentSocket(t *testing.T) {
	policy := filepath.Join(t.TempDir(), "allowlist.json")
	if err := os.WriteFile(policy, []byte(`{"images":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Keep Unix socket paths short; macOS rejects long AF_UNIX paths.
	socketRoot, err := os.MkdirTemp("", "i2")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(socketRoot)
	firstSocket := filepath.Join(socketRoot, "a", "control.sock")
	secondSocket := filepath.Join(socketRoot, "b", "control.sock")
	sweepStarted := make(chan struct{})
	releaseSweep := make(chan struct{})
	var sweeps = startupSweeps
	startupSweeps = func(*containerengine.Engine) recovery.Startup {
		return recovery.Startup{
			RemoveContainers: func(context.Context) ([]string, error) {
				close(sweepStarted)
				<-releaseSweep
				return nil, nil
			},
		}
	}
	defer func() { startupSweeps = sweeps }()

	firstDone := make(chan error, 1)
	firstCtx, cancelFirst := context.WithCancel(context.Background())
	defer cancelFirst()
	go func() {
		firstDone <- serve(firstCtx, config.Config{AllowlistPath: policy}, firstSocket, io.Discard, nil, log.New(io.Discard, "", 0), serveOptions{})
	}()

	select {
	case <-sweepStarted:
	case <-time.After(10 * time.Second):
		select {
		case err := <-firstDone:
			t.Fatalf("first agent stopped before startup sweep: %v", err)
		default:
			t.Fatal("first agent did not reach startup sweep")
		}
	}

	secondDone := make(chan error, 1)
	go func() {
		secondDone <- serve(context.Background(), config.Config{AllowlistPath: policy}, secondSocket, io.Discard, nil, log.New(io.Discard, "", 0), serveOptions{})
	}()
	select {
	case err := <-secondDone:
		if err == nil || !strings.Contains(err.Error(), "another node agent") {
			t.Fatalf("second agent error = %v; want provider lock refusal", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("second agent did not refuse promptly")
	}

	close(releaseSweep)
	cancelFirst()
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first agent stopped with error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("first agent did not stop")
	}
}
