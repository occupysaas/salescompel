package load

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
)

func TestWrittenColumnsMatchesRowShape(t *testing.T) {
	tt := newTestTenant(t)
	in, err := bundle.Open([]string{"../../compat/fixtures/plan-45/clean"}, bundle.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	l := tt.loader(in, "hash", Options{})
	cat, plan, err := l.buildPlan(tt.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Account", "Opportunity", "OpportunityLineItem", "Campaign"} {
		o, err := cat.Object(name)
		if err != nil {
			t.Fatal(err)
		}
		header, problems := objectFile(in, name).Header()
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		var deferred []string
		for _, step := range plan.Records {
			if step.Object == name {
				deferred = step.Deferred
			}
		}
		shape := newRowShape(o, header, deferred)
		cols, id, deleted, ignored := WrittenColumns(o, header)
		want := append(slices.Clone(shape.cols), shape.late...)
		slices.SortFunc(want, func(a, b Column) int { return a.Index - b.Index })
		if len(cols) == 0 || !reflect.DeepEqual(cols, want) || id != shape.idCol || deleted != shape.deletedCol || !slices.Equal(ignored, shape.ignored) {
			t.Errorf("%s: columns or ignored fields differ from row shape", name)
		}
	}
}

func sharedRun(t *testing.T, tt *testTenant, hash string) *Run {
	t.Helper()
	r, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, hash, "org", tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	return r
}

func TestLookupKindAlias(t *testing.T) {
	tt := newTestTenant(t)
	m := NewIDMap(sharedRun(t, tt, "hash"))
	a, b := sfID("005000000000Aaa"), sfID("00G000000000Bbb")
	tt.inTx(func(tx pgx.Tx) {
		for _, id := range []string{a, b} {
			if err := m.Bind(tt.ctx, tx, id, "User", tt.admin); err != nil {
				t.Fatal(err)
			}
		}
		check := func(id, target string, alias bool) {
			t.Helper()
			got, obj, kind, ok, err := m.LookupKind(tt.ctx, tx, id[:15])
			if err != nil || !ok || got != target || obj != "User" || kind != alias {
				t.Fatalf("lookup %s: %s %s %v %v %v", id, got, obj, kind, ok, err)
			}
		}
		for i := 0; i < 2; i++ {
			check(a, tt.admin, false)
			check(b, tt.admin, true)
			m.Reset()
		}
		if err := m.Put(tt.ctx, tx, b, "User", a); err != nil {
			t.Fatal(err)
		}
		m.Reset()
		check(b, a, false)
	})
}

func TestCompleteRun(t *testing.T) {
	tt := newTestTenant(t)
	lookup := func(hash string, want error) {
		t.Helper()
		_, _, err := CompleteRun(tt.ctx, tt.pool, tt.tenant, hash)
		if !errors.Is(err, want) {
			t.Fatalf("run %s: %v, want %v", hash, err, want)
		}
	}
	r := sharedRun(t, tt, "hash")
	lookup("other", ErrNoRun)
	lookup("hash", ErrRunUnfinished)
	var finished time.Time
	tt.inTx(func(tx pgx.Tx) {
		if err := r.CompletePhase(tt.ctx, tx, "complete"); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(tt.ctx, "SELECT finished_at FROM sc_load.runs WHERE id=$1", r.ID).Scan(&finished); err != nil {
			t.Fatal(err)
		}
	})
	sharedRun(t, tt, "hash")
	lookup("hash", ErrRunUnfinished)
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	sharedRun(t, tt, "other")
	got, at, err := CompleteRun(tt.ctx, tt.pool, tt.tenant, "hash")
	if err != nil || got.ID != r.ID || !at.Equal(finished) {
		t.Fatalf("complete %v %v %v", got, at, err)
	}
}

func TestEachOutcomeAcrossRuns(t *testing.T) {
	tt := newTestTenant(t)
	old := sharedRun(t, tt, "old")
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	r := sharedRun(t, tt, "new")
	tt.inTx(func(tx pgx.Tx) {
		ids, err := OwnRunIDs(tt.ctx, tx, r)
		if err != nil || len(ids) != 2 || !slices.Contains(ids, old.ID) || !slices.Contains(ids, r.ID) {
			t.Fatalf("own runs %v %v", ids, err)
		}
		for i, run := range []*Run{r, old} {
			_, err := tx.Exec(tt.ctx, "INSERT INTO sc_load.row_outcomes(run_id,tenant_id,object,row_no,outcome,code,fields) VALUES($1,$2,'Account',$3,'failed','MALFORMED_ID',$4)", run.ID, r.Tenant, 2-i, []string{"Id"})
			if err != nil {
				t.Fatal(err)
			}
		}
		var rows []int64
		err = EachOutcome(tt.ctx, tx, ids, "Account", func(o RowOutcome) error {
			if o.SourceID != "" || o.Outcome != "failed" || o.Code != "MALFORMED_ID" || !slices.Equal(o.Fields, []string{"Id"}) {
				t.Errorf("outcome %+v", o)
			}
			rows = append(rows, o.Row)
			return nil
		})
		if err != nil || !slices.Equal(rows, []int64{1, 2}) {
			t.Fatalf("rows %v %v", rows, err)
		}
	})
}

func TestSourceBinaryKinds(t *testing.T) {
	for _, tc := range []struct {
		kind      bundle.Kind
		key, want string
	}{{bundle.KindExport, "Attachments/source", ""}, {bundle.KindBundle, "ABC", "abc"}} {
		in := &bundle.Input{Kind: tc.kind, Binaries: map[string]bundle.Entry{tc.key: {Path: tc.key}}}
		e, want, ok := SourceBinary(in, "Attachment", []string{fileShaColumn, "Id"}, []string{" ABC ", " source "})
		if !ok || e.Path != tc.key || want != tc.want {
			t.Errorf("%s: %s %s %v", tc.kind, e.Path, want, ok)
		}
	}
}
