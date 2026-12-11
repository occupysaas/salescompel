package platform

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
)

// cancellingTx cancels the request context when graph savepoint `beginAt`
// opens, or right after graph savepoint `commitAt` is released.
type cancellingTx struct {
	pgx.Tx
	cancel            context.CancelFunc
	beginAt, commitAt int
	opened            int
}

func (t *cancellingTx) Begin(ctx context.Context) (pgx.Tx, error) {
	if t.opened++; t.opened == t.beginAt {
		t.cancel()
	}
	inner, err := t.Tx.Begin(ctx)
	if err == nil && t.opened == t.commitAt {
		return &cancelOnCommitTx{Tx: inner, cancel: t.cancel}, nil
	}
	return inner, err
}

type cancelOnCommitTx struct {
	pgx.Tx
	cancel context.CancelFunc
}

func (t *cancelOnCommitTx) Commit(ctx context.Context) error {
	err := t.Tx.Commit(ctx)
	t.cancel()
	return err
}

// A request context cancelled between graphs, or after the last graph but
// before the request commits, gives 500 SERVER_UNAVAILABLE, no result and no
// rows: the request transaction rolls back every graph. spec: Plan 51
func TestCompositeGraphContextCancelled(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	run := func(name string, beginAt, commitAt int) (res CompositeGraphResponse, err error) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		req := CompositeGraphRequest{Graphs: []CompositeGraph{
			graph51("g1", namedCreates("n", 1, name)...), graph51("g2", namedCreates("n", 1, name)...),
		}}
		err = s.within(ctx, a, func(st *Store, p Principal) error {
			var e error
			res, e = executeGraph(ctx, st, p, req, func(ctx context.Context) (pgx.Tx, error) {
				tx, e := st.begin(ctx)
				return &cancellingTx{Tx: tx, cancel: cancel, beginAt: beginAt, commitAt: commitAt}, e
			})
			return e
		})
		return res, err
	}
	// Control: the same setup writes both graphs when nothing is cancelled.
	ok, err := run("P51 cancel control", 0, 0)
	if err != nil || !reflect.DeepEqual(graphSuccess(ok), []bool{true, true}) || countNamed(t, s, a, "P51 cancel control") != 2 {
		t.Fatalf("control run: %v %+v", err, ok)
	}
	for name, at := range map[string][2]int{"P51 cancel between": {2, 0}, "P51 cancel before commit": {0, 2}} {
		res, err := run(name, at[0], at[1])
		var api *APIError
		if !errors.As(err, &api) || api.Status != 500 || api.Code != "SERVER_UNAVAILABLE" || len(res.Graphs) != 0 || countNamed(t, s, a, name) != 0 {
			t.Fatalf("%s: %v %+v", name, err, res)
		}
	}
}
