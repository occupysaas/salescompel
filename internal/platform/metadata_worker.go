package platform

import (
	"context"
	"salescompel/internal/metadeploy"
)

func (s *Store) RunMetadataWorker(ctx context.Context) error {
	return (&metadeploy.Engine{Pool: s.pool}).Run(ctx)
}
