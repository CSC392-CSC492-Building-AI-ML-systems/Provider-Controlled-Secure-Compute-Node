package recovery

import (
	"context"
	"errors"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
)

// Step 1: a successfully delivered result is the only condition that clears
// the active-lease journal.
func TestStep1SuccessfulResultClearsJournal(t *testing.T) {
	reporter := &fakeReporter{}
	journal := NewJournal(t.TempDir(), reporter)
	ctx := context.Background()

	if err := journal.ReportAccepted(ctx, "lease-success"); err != nil {
		t.Fatal(err)
	}
	if err := journal.ReportResult(ctx, lease.Result{
		LeaseID: "lease-success",
		Outcome: lease.OutcomeCompleted,
	}); err != nil {
		t.Fatal(err)
	}
	if got := interrupted(t, journal); got != "" {
		t.Fatalf("Interrupted() = %q; want an empty journal after delivery", got)
	}
}

// Step 2: a failed result delivery remains recoverable and is not silently
// discarded.
func TestStep2FailedResultKeepsJournal(t *testing.T) {
	reporter := &fakeReporter{resultErr: errors.New("coordinator unavailable")}
	journal := NewJournal(t.TempDir(), reporter)
	ctx := context.Background()

	if err := journal.ReportAccepted(ctx, "lease-failed"); err != nil {
		t.Fatal(err)
	}
	if err := journal.ReportResult(ctx, lease.Result{
		LeaseID: "lease-failed",
		Outcome: lease.OutcomeFailed,
	}); err == nil {
		t.Fatal("ReportResult unexpectedly succeeded")
	}
	if got := interrupted(t, journal); got != "lease-failed" {
		t.Fatalf("Interrupted() = %q; want the failed lease retained", got)
	}
}
