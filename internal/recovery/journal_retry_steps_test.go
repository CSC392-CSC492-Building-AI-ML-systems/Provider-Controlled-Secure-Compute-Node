package recovery

import (
	"context"
	"errors"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
)

// Steps 3 and 5: an undelivered result blocks a new acceptance, retries before
// forwarding that acceptance, and allows it only after delivery succeeds.
func TestSteps3And5RetryPendingResultBeforeNewLease(t *testing.T) {
	reporter := &fakeReporter{resultErr: errors.New("coordinator unavailable")}
	journal := NewJournal(t.TempDir(), reporter)
	ctx := context.Background()

	if err := journal.ReportAccepted(ctx, "lease-1"); err != nil {
		t.Fatal(err)
	}
	if err := journal.ReportResult(ctx, resultFor("lease-1")); err == nil {
		t.Fatal("ReportResult unexpectedly succeeded")
	}

	if err := journal.ReportAccepted(ctx, "lease-2"); err == nil {
		t.Fatal("accepted lease-2 while lease-1 was undelivered")
	}
	if got := interrupted(t, journal); got != "lease-1" {
		t.Fatalf("Interrupted() = %q; want lease-1", got)
	}
	for _, event := range reporter.events {
		if event == "accepted lease-2" {
			t.Fatalf("lease-2 was forwarded before retry: %v", reporter.events)
		}
	}

	reporter.resultErr = nil
	if err := journal.ReportAccepted(ctx, "lease-2"); err != nil {
		t.Fatal(err)
	}
	if got := interrupted(t, journal); got != "lease-2" {
		t.Fatalf("Interrupted() = %q; want lease-2", got)
	}
	if len(reporter.results) < 2 || reporter.results[1].LeaseID != "lease-1" {
		t.Fatalf("results = %+v; want a retry for lease-1", reporter.results)
	}
}

func resultFor(leaseID string) lease.Result {
	return lease.Result{LeaseID: leaseID, Outcome: lease.OutcomeCompleted}
}
