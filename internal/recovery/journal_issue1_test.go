package recovery

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/CSC392-CSC492-Building-AI-ML-systems/Provider-Controlled-Secure-Compute-Node/internal/lease"
)

// Issue 1: once a terminal result has been produced, a delivery retry must
// resend that exact result. It must not turn a completed job into a runtime
// failure or discard its exit code and inference payload.
func TestIssue1RetriesEveryTerminalResultExactly(t *testing.T) {
	zero := 0
	nonzero := 137
	cases := []struct {
		name   string
		result lease.Result
	}{
		{
			name: "completed with zero exit code",
			result: lease.Result{
				LeaseID:  "completed",
				Outcome:  lease.OutcomeCompleted,
				ExitCode: &zero,
			},
		},
		{
			name: "failed with process exit code and inference",
			result: lease.Result{
				LeaseID:  "failed",
				Outcome:  lease.OutcomeFailed,
				ExitCode: &nonzero,
				Inference: &lease.InferenceResponse{
					Status:     "ok",
					Model:      "approved-model",
					Response:   "partial output",
					DoneReason: "stop",
					Processor:  "gpu",
				},
			},
		},
		{
			name: "failed before process started",
			result: lease.Result{
				LeaseID: "launch-failed",
				Outcome: lease.OutcomeFailed,
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			reporter := &fakeReporter{resultErr: errors.New("coordinator unavailable")}
			journal := NewJournal(t.TempDir(), reporter)
			ctx := context.Background()

			if err := journal.ReportAccepted(ctx, test.result.LeaseID); err != nil {
				t.Fatal(err)
			}
			if err := journal.ReportResult(ctx, test.result); err == nil {
				t.Fatal("ReportResult unexpectedly succeeded")
			}

			reporter.resultErr = nil
			if err := journal.ReportAccepted(ctx, "next-"+test.result.LeaseID); err != nil {
				t.Fatal(err)
			}
			if len(reporter.results) != 2 {
				t.Fatalf("results = %+v; want initial attempt and one retry", reporter.results)
			}
			if !reflect.DeepEqual(reporter.results[1], test.result) {
				t.Fatalf("retry = %+v; want exact result %+v", reporter.results[1], test.result)
			}
		})
	}
}

func TestIssue1ReportInterruptedUsesPendingTerminalResult(t *testing.T) {
	exitCode := 23
	original := lease.Result{
		LeaseID:  "lease-completed-before-delivery",
		Outcome:  lease.OutcomeCompleted,
		ExitCode: &exitCode,
	}
	reporter := &fakeReporter{resultErr: errors.New("coordinator unavailable")}
	journal := NewJournal(t.TempDir(), reporter)
	ctx := context.Background()

	if err := journal.ReportAccepted(ctx, original.LeaseID); err != nil {
		t.Fatal(err)
	}
	if err := journal.ReportResult(ctx, original); err == nil {
		t.Fatal("ReportResult unexpectedly succeeded")
	}

	reporter.resultErr = nil
	if err := journal.ReportInterrupted(ctx, original.LeaseID); err != nil {
		t.Fatal(err)
	}
	if len(reporter.results) != 2 || !reflect.DeepEqual(reporter.results[1], original) {
		t.Fatalf("results = %+v; want ReportInterrupted to retry %+v", reporter.results, original)
	}
	if got := interrupted(t, journal); got != "" {
		t.Fatalf("journal still names %q after retry", got)
	}
}

func TestIssue1RepeatedFailuresKeepOriginalResultAndBlockAcceptance(t *testing.T) {
	exitCode := 9
	original := lease.Result{LeaseID: "lease-1", Outcome: lease.OutcomeFailed, ExitCode: &exitCode}
	reporter := &fakeReporter{resultErr: errors.New("coordinator unavailable")}
	journal := NewJournal(t.TempDir(), reporter)
	ctx := context.Background()

	if err := journal.ReportAccepted(ctx, original.LeaseID); err != nil {
		t.Fatal(err)
	}
	if err := journal.ReportResult(ctx, original); err == nil {
		t.Fatal("ReportResult unexpectedly succeeded")
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := journal.ReportAccepted(ctx, "lease-next"); err == nil {
			t.Fatal("accepted a new lease while terminal result delivery was failing")
		}
	}
	for i, result := range reporter.results {
		if !reflect.DeepEqual(result, original) {
			t.Fatalf("attempt %d = %+v; want %+v", i, result, original)
		}
	}
	for _, event := range reporter.events {
		if strings.HasPrefix(event, "accepted lease-next") {
			t.Fatalf("forwarded blocked lease: %v", reporter.events)
		}
	}

	reporter.resultErr = nil
	if err := journal.ReportAccepted(ctx, "lease-next"); err != nil {
		t.Fatal(err)
	}
	if got := interrupted(t, journal); got != "lease-next" {
		t.Fatalf("journal = %q; want the newly accepted lease", got)
	}
	if !reflect.DeepEqual(reporter.results[len(reporter.results)-1], original) {
		t.Fatalf("successful retry = %+v; want %+v", reporter.results[len(reporter.results)-1], original)
	}
}
