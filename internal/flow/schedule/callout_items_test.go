package schedule

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// countingRecords counts the calls of Within and Segments and runs the work
// of neither.
type countingRecords struct{ within, segments int }

var _ Segmented = (*countingRecords)(nil)

func (r *countingRecords) Within(context.Context, string, string, func(*records.Tx) error) error {
	r.within++
	return nil
}

func (r *countingRecords) Segments(context.Context, string, string,
	func(context.Context, pgx.Tx, time.Duration) error,
	func(context.Context, pgx.Tx, *metadata.Snapshot) error,
	func(context.Context, *records.Tx, pgx.Tx) error,
	func(context.Context, *records.Tx, pgx.Tx, error) error) error {
	r.segments++
	return nil
}

// TestProcessItemNeverSegmented: a process item runs in a save unit, where
// a callout fails, never in a segment driver, even for a graph that calls
// out; an item of an asynchronous path of such a graph runs in one.
func TestProcessItemNeverSegmented(t *testing.T) {
	f := probe(t, timed, taskStep)
	path := &flow.ScheduledPath{BatchSize: 200, Graph: &flow.Graph{Callouts: true, Trigger: &flow.Trigger{Object: "Account"}}}
	for _, tc := range []struct {
		kind             string
		within, segments int
	}{{"process", 1, 0}, {"async", 0, 1}} {
		counts := &countingRecords{}
		f.w.Records = counts
		k := pathKey{definition: "300000000000028AAA", user: f.user, kind: tc.kind}
		items := []item{{id: "0SI000000000028AAA", record: "001000000000028AAA", kind: tc.kind}}
		if err := f.w.runPath(t.Context(), f.tenant, "callout-items-token", f.user, k, path, run.Origin{}, items); err != nil {
			t.Fatalf("%s: %v", tc.kind, err)
		}
		if counts.within != tc.within || counts.segments != tc.segments {
			t.Fatalf("%s: Within ran %d and Segments %d times, want %d and %d", tc.kind, counts.within, counts.segments, tc.within, tc.segments)
		}
	}
}
