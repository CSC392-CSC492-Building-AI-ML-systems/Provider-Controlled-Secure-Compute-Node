// Package recovery lets the node agent recover from exiting without cleaning
// up, for example after a crash, SIGKILL or power loss. While a lease is
// active its ID is kept in a journal file. On the next start, Run removes the
// containers and job files the old agent left behind and reports the
// journaled lease as failed, so the job is never left without a result.
package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
)

// JournalFile is the journal's name inside the agent's private state directory.
const JournalFile = "active-lease.json"

const maxJournalBytes = 4 << 10

type record struct {
	LeaseID    string    `json:"lease_id"`
	AcceptedAt time.Time `json:"accepted_at"`
}

var _ lease.Coordinator = (*Journal)(nil)

// Journal is a lease.Coordinator that records the accepted lease on disk
// until its result has been reported, then forwards every report to Next.
// A journal left behind means the agent exited while that lease was active.
type Journal struct {
	path string
	next lease.Coordinator
	now  func() time.Time
	mu   sync.Mutex
	// pending is a result that has not been delivered. The journal file still
	// names its lease, so no new lease may be accepted until it is delivered,
	// or the record would be overwritten. Keeping the complete result matters
	// when a completed job's report failed: a retry must preserve its outcome
	// and exit code instead of converting it into an interrupted failure.
	pending *lease.Result
}

// NewJournal keeps its file in dir, which must be private to the provider and
// used by only one agent at a time. The control socket's directory is both.
func NewJournal(dir string, next lease.Coordinator) *Journal {
	return &Journal{path: filepath.Join(dir, JournalFile), next: next, now: time.Now}
}

// Path returns the journal file's location.
func (journal *Journal) Path() string { return journal.path }

// ReportAccepted records the lease before forwarding the acceptance. If the
// lease cannot be recorded it is refused, since a crash would then leave it
// without a result. While an interrupted lease's result is still undelivered,
// delivery is retried first and the new lease is refused if it fails again.
func (journal *Journal) ReportAccepted(ctx context.Context, leaseID string) error {
	journal.mu.Lock()
	var pending *lease.Result
	if journal.pending != nil {
		result := *journal.pending
		pending = &result
	}
	journal.mu.Unlock()
	if pending != nil {
		if err := journal.reportPending(ctx, *pending); err != nil {
			return fmt.Errorf("refusing new lease until the interrupted lease is reported: %w", err)
		}
	}
	if err := journal.write(record{LeaseID: leaseID, AcceptedAt: journal.now().UTC()}); err != nil {
		return fmt.Errorf("record accepted lease: %w", err)
	}
	if err := journal.next.ReportAccepted(ctx, leaseID); err != nil {
		return errors.Join(err, journal.clear(leaseID))
	}
	return nil
}

func (journal *Journal) ReportRejected(ctx context.Context, leaseID string, reason lease.RejectionReason) error {
	return journal.next.ReportRejected(ctx, leaseID, reason)
}

// ReportResult forwards the result, then clears the record only after delivery
// succeeds. If forwarding fails, the record remains available for recovery and
// new leases are blocked until the result can be delivered.
func (journal *Journal) ReportResult(ctx context.Context, result lease.Result) error {
	if err := journal.next.ReportResult(ctx, result); err != nil {
		resultCopy := result
		journal.mu.Lock()
		journal.pending = &resultCopy
		journal.mu.Unlock()
		return err
	}
	return journal.clear(result.LeaseID)
}

// Interrupted returns the lease that was active when a previous agent exited,
// or "" if there is none. An unreadable journal is removed and reported as an
// error, since it cannot name a lease.
func (journal *Journal) Interrupted() (string, error) {
	journal.mu.Lock()
	defer journal.mu.Unlock()
	file, err := os.Open(journal.path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("open lease journal: %w", err)
	}
	contents, err := io.ReadAll(io.LimitReader(file, maxJournalBytes+1))
	file.Close()
	if err != nil {
		return "", fmt.Errorf("read lease journal: %w", err)
	}
	var saved record
	if len(contents) > maxJournalBytes || json.Unmarshal(contents, &saved) != nil || strings.TrimSpace(saved.LeaseID) == "" {
		return "", errors.Join(errors.New("lease journal is corrupt; discarding it"), os.Remove(journal.path))
	}
	return saved.LeaseID, nil
}

// ReportInterrupted reports a lease from a previous agent as failed with no
// exit code. If the report fails, the record is kept for the next start and
// new leases are refused until a retry succeeds.
func (journal *Journal) ReportInterrupted(ctx context.Context, leaseID string) error {
	return journal.reportPending(ctx, lease.Result{LeaseID: leaseID, Outcome: lease.OutcomeFailed})
}

// reportPending retries an in-memory result when one exists for leaseID.
// Otherwise it reports the lease as interrupted, which intentionally has no
// exit code because the agent may have exited before the job finished.
func (journal *Journal) reportPending(ctx context.Context, interrupted lease.Result) error {
	result := interrupted
	journal.mu.Lock()
	if journal.pending != nil && journal.pending.LeaseID == interrupted.LeaseID {
		result = *journal.pending
	}
	journal.mu.Unlock()

	if err := journal.next.ReportResult(ctx, result); err != nil {
		journal.mu.Lock()
		resultCopy := result
		journal.pending = &resultCopy
		journal.mu.Unlock()
		return fmt.Errorf("report interrupted lease %s: %w", result.LeaseID, err)
	}
	journal.mu.Lock()
	if journal.pending != nil && journal.pending.LeaseID == result.LeaseID {
		journal.pending = nil
	}
	journal.mu.Unlock()
	return journal.clear(result.LeaseID)
}

// write replaces the journal atomically, so a crash leaves the old record or
// the new one, never a partial file.
func (journal *Journal) write(saved record) error {
	contents, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	journal.mu.Lock()
	defer journal.mu.Unlock()
	temp, err := os.CreateTemp(filepath.Dir(journal.path), JournalFile+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(append(contents, '\n'))
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temp.Name(), journal.path)
	}
	return err
}

// clear removes the record if it still names leaseID.
func (journal *Journal) clear(leaseID string) error {
	journal.mu.Lock()
	defer journal.mu.Unlock()
	contents, err := os.ReadFile(journal.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read lease journal: %w", err)
	}
	var saved record
	if json.Unmarshal(contents, &saved) == nil && saved.LeaseID != leaseID {
		return nil
	}
	if err := os.Remove(journal.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clear lease journal: %w", err)
	}
	return nil
}
