package platform

import (
	"context"
	"time"

	"salescompel/internal/metadeploy"
)

// runMetadataJob queues an activation job with submit and reads it with result
// until the metadata worker finishes it, at most ruleDeployWait. result reports
// whether the job is done.
func runMetadataJob[T any](ctx context.Context, s *Store, p Principal,
	submit func(context.Context, metadeploy.Querier) (string, error),
	result func(context.Context, metadeploy.Querier, string) (T, bool, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, ruleDeployWait)
	defer cancel()
	var id string
	err := inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (e error) {
		id, e = submit(ctx, q)
		return e
	})
	if err != nil {
		var none T
		return none, dbError(err)
	}
	for {
		var res T
		var done bool
		err = inMetadataTx(ctx, s, p, func(q metadeploy.Querier) (e error) {
			res, done, e = result(ctx, q, id)
			return e
		})
		if err != nil && ctx.Err() == nil {
			return res, dbError(err)
		}
		if err == nil && done {
			return res, nil
		}
		select {
		case <-ctx.Done():
			return res, problem(503, "SERVER_UNAVAILABLE", "The change was queued but hasn't been applied yet. Check that the metadata worker is running, then reload the page.")
		case <-time.After(ruleDeployPoll):
		}
	}
}
