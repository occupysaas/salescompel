package platform

import (
	"context"
	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/metadeploy"
)

// SetCredentialKeys gives the store the operator's credential keys, read once
// at start-up with credkeys.FromEnv (D104-05). nil means none are set.
func (s *Store) SetCredentialKeys(keys *credkeys.Ring) { s.keys = keys }

// RunMetadataWorker converts the credentials stored before Plan 104 in every
// tenant (Task 10), then the External Service registrations stored before
// Plan 105 (Plan 105 Task 14), checks the outbound messages stored before
// Plan 98, then runs the worker. A tenant whose conversion or check fails is
// logged and tried again at the next start; the worker
// still starts. Only a failure to list the tenants, or ctx ending, stops it
// before it claims a job.
func (s *Store) RunMetadataWorker(ctx context.Context) error {
	if err := metadeploy.ConvertStoredCredentials(ctx, s.pool, s.keys, nil); err != nil {
		return err
	}
	if err := metadeploy.ConvertStoredExternalServices(ctx, s.pool, nil); err != nil {
		return err
	}
	if err := metadeploy.CheckStoredMessages(ctx, s.pool, nil); err != nil {
		return err
	}
	e := &metadeploy.Engine{Pool: s.pool, Keys: s.keys}
	if s.runEngine != nil {
		return s.runEngine(ctx, e)
	}
	return e.Run(ctx)
}

// RotateCredentialKeys re-seals every tenant's credential secrets with the
// first of keys (Task 11), as the owner.
func (s *Store) RotateCredentialKeys(ctx context.Context, keys *credkeys.Ring) (credentials.RotateReport, error) {
	return credentials.RotateKeys(ctx, s.pool, keys, credentials.Rotation{})
}
