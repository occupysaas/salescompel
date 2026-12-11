package platform

import (
	"context"

	"salescompel/internal/reconcile"
)

// Reconcile compares the input with this tenant's records and writes the reports.
func (s *Store) Reconcile(ctx context.Context, o reconcile.Options) (reconcile.Result, error) {
	return reconcile.New(s.pool, loadBinder{s}, o).Run(ctx)
}
