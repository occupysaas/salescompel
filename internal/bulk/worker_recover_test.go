package bulk

import (
	"context"
	"testing"
)

// I2: a panic while a job runs fails that job at once; the worker goes on
// to the next job.
func TestWorkerRecoversPanickingJob(t *testing.T) {
	f := setupIngest(t)
	useClock(f.fixture)
	boom := f.job(JobSpec{Operation: "insert"}, "Name\nP1\n")
	f.rec.fail = func(context.Context, string) error { panic("record value must not be logged") }
	w := f.worker("w1")
	ran, e := w.RunOnce(f.ctx)
	if !ran || e != nil {
		t.Fatalf("RunOnce: %v %v", ran, e)
	}
	if got := f.raw(boom.ID); got.State != StateFailed || got.ErrorMessage != msgInternal || got.Reclaims != 0 {
		t.Fatalf("panicked job: %s %q, %d reclaims", got.State, got.ErrorMessage, got.Reclaims)
	}
	f.rec.fail = nil
	next := f.job(JobSpec{Operation: "insert"}, "Name\nP2\n")
	if ran, e = w.RunOnce(f.ctx); !ran || e != nil {
		t.Fatalf("RunOnce after the panic: %v %v", ran, e)
	}
	if got := f.raw(next.ID); got.State != StateJobComplete {
		t.Fatalf("next job: %s %q", got.State, got.ErrorMessage)
	}
}
