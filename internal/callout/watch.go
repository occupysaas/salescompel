package callout

import "context"

// Watch is told when a callout begins and ends. A caller that bounds its own
// work by time puts one on the context (WithWatch), so that the time its
// callouts take, which the callout limits bound, need not count against
// that bound. Callouts may overlap, so Begin and End calls may too; every
// Begin is followed by one End.
type Watch interface {
	// Begin is called before a callout waits for its slot and sends.
	Begin()
	// End is called when the callout is over, its response read or failed.
	End()
}

type watchKey struct{}

// WithWatch returns ctx with w told of every callout made with it.
func WithWatch(ctx context.Context, w Watch) context.Context {
	return context.WithValue(ctx, watchKey{}, w)
}

func watching(ctx context.Context) Watch {
	w, _ := ctx.Value(watchKey{}).(Watch)
	return w
}
