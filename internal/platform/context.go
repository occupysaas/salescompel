package platform

import (
	"context"
	"net/http"
	"time"
)

// clientKey holds the request's own context (cancelled when the client goes
// away) inside the time-bound one, for routes that run past the bound.
type clientKey struct{}

// requestBound is how long a request may take.
const requestBound = 15 * time.Second

// boundRequest bounds every request's context; a variable so tests can end
// the bound on cue instead of waiting 15 s.
var boundRequest = func(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, requestBound)
}

func timeBound(r *http.Request) (context.Context, context.CancelFunc) {
	client := r.Context()
	return boundRequest(context.WithValue(client, clientKey{}, client))
}

// longContext detaches ctx from the request's 15 s bound for a route that
// streams a large body (uploads, result downloads): it lasts up to limit,
// and still ends when the client goes away.
func longContext(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	out, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	client, ok := ctx.Value(clientKey{}).(context.Context)
	if !ok {
		return out, cancel
	}
	stop := context.AfterFunc(client, cancel)
	return out, func() { stop(); cancel() }
}
