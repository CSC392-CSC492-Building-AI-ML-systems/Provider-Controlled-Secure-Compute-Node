package recovery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
)

// A second journal over the same directory acts as the restarted agent.
func TestRunReportsInterruptedLeaseAfterCleanup(t *testing.T) {
	dir := t.TempDir()
	if err := NewJournal(dir, &fakeReporter{}).ReportAccepted(context.Background(), "lease-1"); err != nil {
		t.Fatal(err)
	}

	next := &fakeReporter{}
	journal := NewJournal(dir, next)
	var steps []string
	var logs bytes.Buffer
	err := Run(context.Background(), Startup{
		Journal: journal,
		RemoveContainers: func(context.Context) ([]string, error) {
			steps = append(steps, "containers")
			return []string{"compute-node-abc"}, nil
		},
		RemoveWorkspaces: func() ([]string, error) {
			steps = append(steps, "workspaces")
			return []string{"/tmp/compute-node-job-1"}, nil
		},
		Logger: log.New(&logs, "", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(steps, ",") != "containers,workspaces" {
		t.Fatalf("steps = %v", steps)
	}
	if len(next.results) != 1 {
		t.Fatalf("results = %+v", next.results)
	}
	if result := next.results[0]; result.LeaseID != "lease-1" || result.Outcome != lease.OutcomeFailed || result.ExitCode != nil {
		t.Fatalf("result = %+v, want lease-1 failed with no exit code", result)
	}
	if got := interrupted(t, journal); got != "" {
		t.Fatalf("journal still names %q after the report", got)
	}
	for _, want := range []string{"compute-node-abc", "compute-node-job-1", "lease-1"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs do not mention %s:\n%s", want, logs.String())
		}
	}

	// Nothing is reported twice.
	if err := Run(context.Background(), Startup{Journal: journal, Logger: log.New(&logs, "", 0)}); err != nil {
		t.Fatal(err)
	}
	if len(next.results) != 1 {
		t.Fatalf("second start reported %+v", next.results)
	}
}

func TestRunKeepsJournalWhenReportFails(t *testing.T) {
	dir := t.TempDir()
	if err := NewJournal(dir, &fakeReporter{}).ReportAccepted(context.Background(), "lease-1"); err != nil {
		t.Fatal(err)
	}
	journal := NewJournal(dir, &fakeReporter{resultErr: errors.New("coordinator down")})
	var logs bytes.Buffer
	if err := Run(context.Background(), Startup{Journal: journal, Logger: log.New(&logs, "", 0)}); err != nil {
		t.Fatalf("a failed report stopped startup: %v", err)
	}
	if got := interrupted(t, journal); got != "lease-1" {
		t.Fatalf("Interrupted() = %q; the next start must retry", got)
	}
	if !strings.Contains(logs.String(), "refusing new leases") {
		t.Fatalf("logs = %s", logs.String())
	}
}

func TestUndeliveredInterruptedResultIsNotLostToANewLease(t *testing.T) {
	dir := t.TempDir()
	if err := NewJournal(dir, &fakeReporter{}).ReportAccepted(context.Background(), "lease-1"); err != nil {
		t.Fatal(err)
	}
	next := &fakeReporter{resultErr: errors.New("coordinator down")}
	journal := NewJournal(dir, next)
	ctx := context.Background()
	if err := Run(ctx, Startup{Journal: journal, Logger: log.New(&bytes.Buffer{}, "", 0)}); err != nil {
		t.Fatal(err)
	}

	// While delivery keeps failing, a new lease is refused and the record stays.
	if err := journal.ReportAccepted(ctx, "lease-2"); err == nil {
		t.Fatal("accepted a lease while the interrupted result was undelivered")
	}
	if got := interrupted(t, journal); got != "lease-1" {
		t.Fatalf("Interrupted() = %q; the interrupted lease was overwritten", got)
	}
	for _, event := range next.events {
		if strings.HasPrefix(event, "accepted") {
			t.Fatalf("forwarded %v; lease-2 must not be accepted", next.events)
		}
	}

	// Once delivery works, it is retried first and the new lease goes ahead.
	next.resultErr = nil
	if err := journal.ReportAccepted(ctx, "lease-2"); err != nil {
		t.Fatal(err)
	}
	if len(next.results) < 1 || next.results[len(next.results)-1].LeaseID != "lease-1" ||
		next.results[len(next.results)-1].Outcome != lease.OutcomeFailed {
		t.Fatalf("results = %+v, want lease-1 reported failed", next.results)
	}
	if got := interrupted(t, journal); got != "lease-2" {
		t.Fatalf("Interrupted() = %q, want the new lease", got)
	}
}

func TestRunRefusesToStartWithLeftoverContainer(t *testing.T) {
	dir := t.TempDir()
	if err := NewJournal(dir, &fakeReporter{}).ReportAccepted(context.Background(), "lease-1"); err != nil {
		t.Fatal(err)
	}
	journal := NewJournal(dir, &fakeReporter{})
	workspaces := false
	err := Run(context.Background(), Startup{
		Journal: journal,
		RemoveContainers: func(context.Context) ([]string, error) {
			return nil, errors.New("remove orphaned container compute-node-abc: busy")
		},
		RemoveWorkspaces: func() ([]string, error) { workspaces = true; return nil, nil },
		Logger:           log.New(&bytes.Buffer{}, "", 0),
	})
	if err == nil || !strings.Contains(err.Error(), "compute-node-abc") {
		t.Fatalf("Run() = %v, want the leftover container named", err)
	}
	if workspaces {
		t.Fatal("removed job files still mounted by a leftover container")
	}
	if got := interrupted(t, journal); got != "lease-1" {
		t.Fatalf("Interrupted() = %q; the lease must be reported once cleanup succeeds", got)
	}
}

func TestRunWithoutPodmanStillRecovers(t *testing.T) {
	dir := t.TempDir()
	if err := NewJournal(dir, &fakeReporter{}).ReportAccepted(context.Background(), "lease-1"); err != nil {
		t.Fatal(err)
	}
	next := &fakeReporter{}
	err := Run(context.Background(), Startup{
		Journal: NewJournal(dir, next),
		RemoveContainers: func(context.Context) ([]string, error) {
			return nil, fmt.Errorf("list orphaned containers: %w", exec.ErrNotFound)
		},
		RemoveWorkspaces: func() ([]string, error) { return nil, errors.New("permission denied") },
		Logger:           log.New(&bytes.Buffer{}, "", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.results) != 1 || next.results[0].Outcome != lease.OutcomeFailed {
		t.Fatalf("results = %+v", next.results)
	}
}
