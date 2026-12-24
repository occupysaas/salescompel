package platform

import (
	"context"
	"salescompel/internal/credkeys"
	"salescompel/internal/metadeploy"
)

// SetCredentialKeys gives the store the operator's credential keys, read once
// at start-up with credkeys.FromEnv (D104-05). nil means none are set.
func (s *Store) SetCredentialKeys(keys *credkeys.Ring) { s.keys = keys }

func (s *Store) RunMetadataWorker(ctx context.Context) error {
	return (&metadeploy.Engine{Pool: s.pool, Keys: s.keys}).Run(ctx)
}
