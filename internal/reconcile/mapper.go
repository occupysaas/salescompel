package reconcile

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/load"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

type Mapper interface {
	Map(ctx context.Context, tx pgx.Tx, sourceID string) (target, object string, alias, ok bool, err error)
}

type loadMapper struct{ ids *load.IDMap }

func LoadMapper(run *load.Run) Mapper { return loadMapper{load.NewIDMap(run)} }
func (m loadMapper) Map(ctx context.Context, tx pgx.Tx, sourceID string) (string, string, bool, bool, error) {
	// The load keys an 18-character source with a malformed checksum by its first 15 characters.
	if len(sourceID) == 18 {
		sourceID = sourceID[:15]
	}
	return m.ids.LookupKind(ctx, tx, sourceID)
}

type identityMapper struct{ cat metadata.Snapshot }

func IdentityMapper(cat metadata.Snapshot) Mapper { return identityMapper{cat} }
func (m identityMapper) Map(_ context.Context, _ pgx.Tx, sourceID string) (string, string, bool, bool, error) {
	id, err := recordid.Normalize("", sourceID)
	if err != nil {
		return "", "", false, false, nil
	}
	o, ok := m.cat.ObjectByPrefix(id[:3])
	return id, o.Name, false, ok, nil
}
