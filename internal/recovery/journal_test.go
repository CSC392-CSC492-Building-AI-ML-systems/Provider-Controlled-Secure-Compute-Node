package recovery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
)

type fakeReporter struct {
	mu        sync.Mutex
	events    []string
	results   []lease.Result
	acceptErr error
	resultErr error
}

func (reporter *fakeReporter) ReportAccepted(_ context.Context, id string) error {
	reporter.mu.Lock()
	defer reporter.mu.Unlock()
	reporter.events = append(reporter.events, "accepted "+id)
	return reporter.acceptErr
}

func (reporter *fakeReporter) ReportRejected(_ context.Context, id string, reason lease.RejectionReason) error {
	reporter.mu.Lock()
	defer reporter.mu.Unlock()
	reporter.events = append(reporter.events, fmt.Sprintf("rejected %s %s", id, reason))
	return nil
}

func (reporter *fakeReporter) ReportResult(_ context.Context, result lease.Result) error {
	reporter.mu.Lock()
	defer reporter.mu.Unlock()
	reporter.events = append(reporter.events, fmt.Sprintf("result %s %s", result.LeaseID, result.Outcome))
	reporter.results = append(reporter.results, result)
	return reporter.resultErr
}

func interrupted(t *testing.T, journal *Journal) string {
	t.Helper()
	id, err := journal.Interrupted()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestJournalRecordsLeaseUntilResult(t *testing.T) {
	next := &fakeReporter{}
	journal := NewJournal(t.TempDir(), next)
	ctx := context.Background()

	if err := journal.ReportAccepted(ctx, "lease-1"); err != nil {
		t.Fatal(err)
	}
	if got := interrupted(t, journal); got != "lease-1" {
		t.Fatalf("Interrupted() = %q while the lease runs", got)
	}
	if info, err := os.Stat(journal.Path()); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("journal file = %v, %v; want mode 600", info, err)
	}
	if err := journal.ReportRejected(ctx, "lease-2", lease.RejectionAlreadyActive); err != nil {
		t.Fatal(err)
	}
	if got := interrupted(t, journal); got != "lease-1" {
		t.Fatalf("rejecting another offer changed the journal to %q", got)
	}
	if err := journal.ReportResult(ctx, lease.Result{LeaseID: "lease-1", Outcome: lease.OutcomeCompleted}); err != nil {
		t.Fatal(err)
	}
	if got := interrupted(t, journal); got != "" {
		t.Fatalf("Interrupted() = %q after the result", got)
	}
	want := []string{"accepted lease-1", "rejected lease-2 already_active", "result lease-1 completed"}
	if strings.Join(next.events, ",") != strings.Join(want, ",") {
		t.Fatalf("forwarded %v, want %v", next.events, want)
	}
}

func TestJournalClearsWhenAcceptanceFails(t *testing.T) {
	journal := NewJournal(t.TempDir(), &fakeReporter{acceptErr: errors.New("coordinator down")})
	if err := journal.ReportAccepted(context.Background(), "lease-1"); err == nil {
		t.Fatal("ReportAccepted hid the coordinator error")
	}
	if got := interrupted(t, journal); got != "" {
		t.Fatalf("Interrupted() = %q for a lease that was never accepted", got)
	}
}

func TestJournalKeepsLeaseWhenResultReportFails(t *testing.T) {
	next := &fakeReporter{resultErr: errors.New("coordinator down")}
	journal := NewJournal(t.TempDir(), next)
	ctx := context.Background()
	if err := journal.ReportAccepted(ctx, "lease-1"); err != nil {
		t.Fatal(err)
	}
	if err := journal.ReportResult(ctx, lease.Result{LeaseID: "lease-1", Outcome: lease.OutcomeCompleted}); err == nil {
		t.Fatal("ReportResult hid the coordinator error")
	}
	if got := interrupted(t, journal); got != "lease-1" {
		t.Fatalf("Interrupted() = %q; failed delivery must remain recoverable", got)
	}
}

func TestJournalRefusesLeaseItCannotRecord(t *testing.T) {
	next := &fakeReporter{}
	journal := NewJournal(t.TempDir()+"/missing", next)
	if err := journal.ReportAccepted(context.Background(), "lease-1"); err == nil {
		t.Fatal("accepted a lease that could not be journaled")
	}
	if len(next.events) != 0 {
		t.Fatalf("forwarded %v before the lease was recorded", next.events)
	}
}

func TestJournalDiscardsCorruptFile(t *testing.T) {
	journal := NewJournal(t.TempDir(), &fakeReporter{})
	if err := os.WriteFile(journal.Path(), []byte(`{"lease_id":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if id, err := journal.Interrupted(); err == nil || id != "" {
		t.Fatalf("Interrupted() = %q, %v; want an error", id, err)
	}
	if _, err := os.Stat(journal.Path()); !os.IsNotExist(err) {
		t.Fatalf("corrupt journal kept: %v", err)
	}
}
