package load

import (
	"context"
	"errors"
	"testing"

	"salescompel/internal/bundle"
)

// stopAtMetadata leaves an unfinished run of in behind, stopped before its
// records phase.
func (tt *testTenant) stopAtMetadata(in *bundle.Input, opts Options) *Loader {
	tt.t.Helper()
	l := tt.runLoader(in, opts)
	l.in.Metadata = []byte("metadata")
	stop := errors.New("stop at metadata")
	if _, err := l.Run(tt.ctx, readyDry, func(context.Context, []byte) ([]LeftOut, error) { return nil, stop }); !errors.Is(err, stop) {
		tt.t.Fatalf("wanted a stop at metadata, got %v", err)
	}
	return l
}

// A resume takes the conflict policy and the retry state the run was
// opened with, whatever the flag says now.
func TestDeltaResumeKeepsOverwrite(t *testing.T) {
	tt := newTestTenant(t)
	in := tt.conflictingDelta()
	first := tt.runDelta(in, Options{}, 4)
	stopped := tt.stopAtMetadata(in, Options{OnConflict: "overwrite"})
	res := tt.mustRun(tt.runLoader(in, Options{}))
	if res.Exit != 0 || res.Run.ID != stopped.run.ID || res.Run.State != "complete" {
		t.Fatalf("resume exit %d run %s state %s", res.Exit, res.Run.ID, res.Run.State)
	}
	l := tt.runLoader(in, Options{})
	l.run = &res.Run
	if k, c, _ := tt.outcome(l, "Account", 1); k != "updated" || c != codeConflictOverwritten {
		t.Fatal(k, c)
	}
	if tt.count("SELECT count(*) FROM sc_load.row_outcomes WHERE tenant_id=$1 AND run_id=$2", res.Run.ID) != 1 {
		t.Fatal("resumed retry wrote rows that were not kept")
	}
	if tt.count("SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1 AND id=$2 AND options->>'retryOf'=$3", res.Run.ID, first.run.ID) != 1 {
		t.Fatal("retry does not name the run it retries")
	}
}

func TestDeltaResumeKeepsKeep(t *testing.T) {
	tt := newTestTenant(t)
	in := tt.conflictingDelta()
	stopped := tt.stopAtMetadata(in, Options{})
	res := tt.mustRun(tt.runLoader(in, Options{OnConflict: "overwrite"}))
	if res.Exit != 4 || res.Run.ID != stopped.run.ID {
		t.Fatalf("resume exit %d run %s", res.Exit, res.Run.ID)
	}
	l := tt.runLoader(in, Options{})
	l.run = &res.Run
	if k, c, _ := tt.outcome(l, "Account", 1); k != "skipped" || c != codeConflictKept {
		t.Fatal(k, c)
	}
}
