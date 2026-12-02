package recovery

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
)

// Steps 1-6: exercise the complete recovery contract across a simulated
// restart. Cleanup must finish before the interrupted result is reported; a
// failed report must block the next lease; and a later retry must unblock it.
func TestSteps1Through6EndToEnd(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	initialReporter := &fakeReporter{}
	if err := NewJournal(dir, initialReporter).ReportAccepted(ctx, "lease-crashed"); err != nil {
		t.Fatal(err)
	}

	reporter := &fakeReporter{resultErr: errors.New("coordinator unavailable")}
	journal := NewJournal(dir, reporter)
	var steps []string
	var logs bytes.Buffer
	err := Run(ctx, Startup{
		Journal: journal,
		RemoveContainers: func(context.Context) ([]string, error) {
			steps = append(steps, "containers")
			return []string{"compute-node-0123456789abcdef0123456789abcdef"}, nil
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
	if got := strings.Join(steps, ","); got != "containers,workspaces" {
		t.Fatalf("cleanup order = %q; want containers,workspaces", got)
	}
	if got := interrupted(t, journal); got != "lease-crashed" {
		t.Fatalf("Interrupted() = %q; want the undelivered interrupted lease", got)
	}
	if !strings.Contains(logs.String(), "refusing new leases") {
		t.Fatalf("recovery logs = %q; want the lease gate", logs.String())
	}

	if err := journal.ReportAccepted(ctx, "lease-next"); err == nil {
		t.Fatal("accepted a new lease while recovery delivery was failing")
	}
	for _, event := range reporter.events {
		if event == "accepted lease-next" {
			t.Fatalf("forwarded lease-next before recovery succeeded: %v", reporter.events)
		}
	}

	reporter.resultErr = nil
	if err := journal.ReportAccepted(ctx, "lease-next"); err != nil {
		t.Fatal(err)
	}
	if got := interrupted(t, journal); got != "lease-next" {
		t.Fatalf("Interrupted() = %q; want lease-next", got)
	}
	if len(reporter.results) != 3 {
		t.Fatalf("recovery results = %+v; want startup plus two retry attempts", reporter.results)
	}
	for _, result := range reporter.results {
		if result.LeaseID != "lease-crashed" || result.Outcome != lease.OutcomeFailed {
			t.Fatalf("recovery results = %+v; want failed lease-crashed attempts", reporter.results)
		}
	}
}
