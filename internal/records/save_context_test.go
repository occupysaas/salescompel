package records

import (
	"context"
	"testing"
)

func requireLimitError(t *testing.T, err error, want string) {
	t.Helper()
	e, ok := err.(*LimitError)
	if !ok || e.Message != want || e.Error() != want {
		t.Fatalf("got %T %v, want *LimitError with message %q", err, err, want)
	}
}

func TestQueryLimit(t *testing.T) {
	u := unit(BeginUnit(context.Background()))
	for i := 0; i < 100; i++ {
		if err := u.countQuery(1); err != nil {
			t.Fatal(err)
		}
	}
	requireLimitError(t, u.countQuery(1), "Too many SOQL queries: 101")
}

func TestQueryRowLimit(t *testing.T) {
	u := unit(BeginUnit(context.Background()))
	if err := u.countQuery(50000); err != nil {
		t.Fatal(err)
	}
	requireLimitError(t, u.countQuery(1), "Too many query rows: 50001")
}

func TestDMLStatementLimit(t *testing.T) {
	u := unit(BeginUnit(context.Background()))
	for i := 0; i < 150; i++ {
		if err := u.countDML(1); err != nil {
			t.Fatal(err)
		}
	}
	requireLimitError(t, u.countDML(1), "Too many DML statements: 151")
}

func TestDMLRowLimit(t *testing.T) {
	u := unit(BeginUnit(context.Background()))
	if err := u.countDML(10000); err != nil {
		t.Fatal(err)
	}
	requireLimitError(t, u.countDML(1), "Too many DML rows: 10001")
}

func TestDepthLimit(t *testing.T) {
	u := unit(BeginUnit(context.Background()))
	var leaves []func()
	for i := 0; i < 16; i++ {
		leave, err := u.enter()
		if err != nil {
			t.Fatal(err)
		}
		leaves = append(leaves, leave)
	}
	_, err := u.enter()
	requireLimitError(t, err, "maximum trigger depth exceeded")
	for i := len(leaves) - 1; i >= 0; i-- {
		leaves[i]()
		if u.depth != i {
			t.Fatalf("depth after leave = %d, want %d", u.depth, i)
		}
	}
}

func TestResetChunk(t *testing.T) {
	u := unit(BeginUnit(context.Background()))
	leave, err := u.enter()
	if err != nil {
		t.Fatal(err)
	}
	defer leave()
	u.entered("001A")
	for i := 0; i < 100; i++ {
		if err := u.countQuery(500); err != nil {
			t.Fatal(err)
		}
	}
	if err := u.countDML(10000); err != nil {
		t.Fatal(err)
	}
	u.resetChunk()
	if err := u.countQuery(1); err != nil {
		t.Fatal(err)
	}
	if err := u.countDML(1); err != nil {
		t.Fatal(err)
	}
	if u.dmlStatements != 1 || u.depth != 1 || u.entered("001A") != 2 {
		t.Fatal("unexpected DML statement count, depth or entry count after reset")
	}
}

func TestEntryCount(t *testing.T) {
	u := unit(BeginUnit(context.Background()))
	for i := 1; i <= 3; i++ {
		if got := u.entered("001A"); got != i {
			t.Fatalf("001A entry count = %d, want %d", got, i)
		}
	}
	if got := u.entered("001B"); got != 1 {
		t.Fatalf("001B entry count = %d, want 1", got)
	}
}

func TestBeginUnitFresh(t *testing.T) {
	ctx := context.Background()
	if unit(ctx) != nil {
		t.Fatal("unexpected unit on background context")
	}
	outerCtx := BeginUnit(ctx)
	outer := unit(outerCtx)
	if err := outer.countQuery(50000); err != nil {
		t.Fatal(err)
	}
	if err := outer.countDML(10000); err != nil {
		t.Fatal(err)
	}
	inner := unit(BeginUnit(outerCtx))
	if inner.queries != 0 || inner.queryRows != 0 || inner.dmlStatements != 0 || inner.dmlRows != 0 {
		t.Fatal("inner unit inherited counters")
	}
	if err := inner.countQuery(1); err != nil {
		t.Fatal(err)
	}
	if err := inner.countDML(1); err != nil {
		t.Fatal(err)
	}
	if outer.queries != 1 || outer.queryRows != 50000 || outer.dmlStatements != 1 || outer.dmlRows != 10000 {
		t.Fatal("inner unit changed outer counters")
	}
}
