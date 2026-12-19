package platform

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// maxFailedGraphs is the number of failed graphs after which every later graph
// is halted without running. D51-12
const maxFailedGraphs = 14

// CompositeGraph runs a Composite Graph request in the caller's tenant scope.
func (s *Store) CompositeGraph(ctx context.Context, p Principal, req CompositeGraphRequest) (CompositeGraphResponse, error) {
	var out CompositeGraphResponse
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		var e error
		out, e = executeGraph(ctx, s, p, req, func(ctx context.Context) (pgx.Tx, error) { return s.begin(ctx) })
		return e
	})
	return out, e
}

// executeGraph runs every graph in one request transaction, each graph all or
// nothing inside its own savepoint. A request error is returned before any
// transaction; a storage failure rolls back every graph. spec: Plan 51
func executeGraph(ctx context.Context, s *Store, p Principal, req CompositeGraphRequest, begin func(context.Context) (pgx.Tx, error)) (CompositeGraphResponse, error) {
	empty := CompositeGraphResponse{}
	if p.Catalog == nil {
		return empty, compositeUnavailable(nil)
	}
	plans, err := planGraph(req)
	if err != nil {
		return empty, err
	}
	tx, err := begin(ctx)
	if err != nil {
		return empty, compositeUnavailable(err)
	}
	closed := false
	defer func() {
		if !closed {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = tx.Rollback(cleanup)
		}
	}()
	out := CompositeGraphResponse{Graphs: make([]CompositeGraphResult, len(req.Graphs))}
	failed := 0
	for i, g := range req.Graphs {
		sub := CompositeRequest{AllOrNone: true, CompositeRequest: g.CompositeRequest}
		if failed > maxFailedGraphs {
			out.Graphs[i] = CompositeGraphResult{GraphID: g.GraphID, GraphResponse: haltedGraph(sub)}
			continue
		}
		resp, halted, err := runComposite(ctx, s, p, sub, plans[i], func(ctx context.Context) (pgx.Tx, error) { return tx.Begin(ctx) })
		if err != nil {
			// runComposite returns only 500s today; a 4xx would pass unchanged.
			var api *APIError
			if errors.As(err, &api) && api.Status < 500 && ctx.Err() == nil {
				return empty, err
			}
			return empty, compositeUnavailable(err)
		}
		if halted {
			failed++
		}
		out.Graphs[i] = CompositeGraphResult{GraphID: g.GraphID, GraphResponse: resp, IsSuccessful: !halted}
	}
	if ctx.Err() != nil {
		return empty, compositeUnavailable(ctx.Err())
	}
	if err := tx.Commit(ctx); err != nil {
		return empty, compositeUnavailable(err)
	}
	closed = true
	return out, nil
}

// haltedGraph is the response of a graph that was not run: every node gets
// the entry haltAll writes for a halted node.
func haltedGraph(req CompositeRequest) CompositeResponse {
	return haltAll(req, -1, 0, nil, nil)
}
