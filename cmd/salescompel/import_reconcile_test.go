package main

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"

	"salescompel/internal/bundle"
	"salescompel/internal/reconcile"
)

func TestParseReconcile(t *testing.T) {
	prefix := []string{"import", "reconcile"}
	for _, flags := range [][]string{{"input"}, {"--tenant", "test"}, {"--tenant", "test", "--max-entry-size", "0", "input"}} {
		code, err := importEntry(append(prefix, flags...), new(bytes.Buffer))
		if code != 1 || err == nil || err.Error() != reconcileUsage {
			t.Fatalf("%v: got %d, %v", flags, code, err)
		}
	}
	opts, err := parseReconcile(append(prefix, "--tenant", "test", "input"))
	want := reconcile.Options{Tenant: "test", Inputs: []string{"input"}, Limits: bundle.DefaultLimits, Out: "./reconcile-report", Chunk: 200}
	if err != nil || !reflect.DeepEqual(opts, want) {
		t.Fatalf("defaults: %+v, %v", opts, err)
	}
	opts, err = parseReconcile(append(prefix, "--tenant", "test", "--metadata", "meta.zip", "--run", "run", "--out", "report", "--source-org", "source", "--namespace", "ns", "--force", "--max-entry-size", "123", "a", "b"))
	want.Metadata, want.RunID, want.Out, want.SourceOrg, want.Namespace = "meta.zip", "run", "report", "source", "ns"
	want.Force, want.Limits.MaxEntry, want.Inputs = true, 123, []string{"a", "b"}
	if err != nil || !reflect.DeepEqual(opts, want) {
		t.Fatalf("overrides: %+v, %v", opts, err)
	}
	opts, err = parseReconcile(append(prefix, "--tenant", "test", "--base", "full", "--base", "first", "last"))
	if err != nil || !reflect.DeepEqual(opts.Bases, []string{"full", "first"}) || !reflect.DeepEqual(opts.Inputs, []string{"last"}) {
		t.Fatalf("bases: %+v, %v", opts, err)
	}
}

func TestReconcileExitCodes(t *testing.T) {
	for _, tc := range []struct {
		exit        int
		mode        string
		unexplained int64
		err         error
		stdout      string
	}{
		{0, "export", 0, nil, "reconcile: export, 0 unexplained, 7 explained, report dir\n"},
		{4, "load", 2, nil, "reconcile: load, 2 unexplained, 7 explained, report dir\n"},
		{5, "", 0, reconcile.ErrNothingToCompare, ""},
		{3, "", 0, errors.New("invalid input"), ""},
		{1, "", 0, errors.New("database unavailable"), ""},
	} {
		var out, diag bytes.Buffer
		run := func(context.Context, reconcile.Options) (reconcile.Result, error) {
			return reconcile.Result{Exit: tc.exit, Report: reconcile.Report{Mode: tc.mode, Explained: 7, Unexplained: tc.unexplained, Notes: []string{"private detail"}}}, tc.err
		}
		code, err := reconcileWith(context.Background(), run, reconcile.Options{Out: "dir"}, &out, &diag)
		if code != tc.exit || (err != nil) != (tc.exit == 1) || out.String() != tc.stdout {
			t.Fatalf("exit %d: got %d, %v, stdout %q", tc.exit, code, err, &out)
		}
		if (tc.exit == 3 || tc.exit == 5) && !bytes.Contains(diag.Bytes(), []byte(tc.err.Error())) {
			t.Errorf("exit %d: missing diagnostic", code)
		}
	}
}
