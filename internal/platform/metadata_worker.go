package platform

import (
	"context"
	"salescompel/internal/credkeys"
	"salescompel/internal/metadeploy"
)

// SetCredentialKeys gives the store the operator's credential keys, read once
// at start-up with credkeys.FromEnv (D104-05). nil means none are set.
func (s *Store) SetCredentialKeys(keys *credkeys.Ring) { s.keys = keys }

// RunMetadataWorker converts the credentials stored before Plan 104 in every
// tenant (Task 10), then runs the worker. A tenant whose conversion fails is
// logged and converted at the next start; the worker still starts. Only a
// failure to list the tenants, or ctx ending, stops it before it claims a
// job.
func (s *Store) RunMetadataWorker(ctx context.Context) error {
	if err := metadeploy.ConvertStoredCredentials(ctx, s.pool, s.keys, nil); err != nil {
		return err
	}
	e := &metadeploy.Engine{Pool: s.pool, Keys: s.keys}
	if s.runEngine != nil {
		return s.runEngine(ctx, e)
	}
	return e.Run(ctx)
}
