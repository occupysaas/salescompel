package load

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// Remap reasons (spec "Source IDs").
const (
	reasonPrefixMismatch = "prefix-mismatch"
	reasonIDTaken        = "id-taken"
	reasonIDMalformed    = "id-malformed"
)

// chooseID applies the source ID rules for a record of o: the ID kept, in
// its 18-character form, with reason empty; or id empty and the reason the
// record gets a new ID. An ID is taken when a record has it, live or in the
// recycle bin, or an ID map row targets it. Within o's prefix only o's
// tables can hold it, since every ID carries its object's prefix.
func chooseID(ctx context.Context, tx pgx.Tx, o metadata.Object, sourceID string) (id string, reason string, err error) {
	if len(sourceID) < 3 {
		return "", reasonIDMalformed, nil
	}
	id, err = recordid.Normalize(sourceID[:3], sourceID)
	if err != nil {
		return "", reasonIDMalformed, nil
	}
	if o.Prefix == "" || id[:3] != o.Prefix {
		return "", reasonPrefixMismatch, nil
	}
	query := "SELECT EXISTS(SELECT FROM " + o.TableSQL() + " WHERE tenant_id=$1 AND id=$2)"
	if metadata.Recyclable(o) {
		query += " OR EXISTS(SELECT FROM " + metadata.BinTableSQL(o) + " WHERE tenant_id=$1 AND id=$2)"
	}
	query += " OR EXISTS(SELECT FROM sc_load.id_map WHERE tenant_id=$1 AND target_id=$2)"
	var taken bool
	if err = tx.QueryRow(ctx, query, o.Tenant, id).Scan(&taken); err != nil {
		return "", "", err
	}
	if taken {
		return "", reasonIDTaken, nil
	}
	return id, "", nil
}

// mapKey is the ID map key for a row's source ID: its 18-character form,
// or for an 18-character ID with a wrong checksum, the form its first 15
// characters give. ok is false for an ID that can't be keyed (empty or
// not an ID at all); such a row fails, since it can't be loaded once only.
func mapKey(sourceID string) (string, bool) {
	if id, ok := normalizeID(sourceID); ok {
		return id, true
	}
	if len(sourceID) == 18 {
		return normalizeID(sourceID[:15])
	}
	return "", false
}

// adoptPrefix gives an empty custom object the source org's key prefix
// before its first chunk (spec "Source IDs"), in its own transaction
// holding the catalog lock exclusively. It returns the reason when the
// prefix was not adopted ("" when adopted or nothing to adopt), and
// whether the catalog changed.
func (l *Loader) adoptPrefix(ctx context.Context, o metadata.Object, file *bundle.ObjectFile) (reason string, changed bool, err error) {
	if o.Standard {
		return "", false, nil
	}
	prefixes := map[string]bool{}
	err = eachRow(file, func(_ int, r map[string]string) error {
		if id, ok := normalizeID(r["id"]); ok {
			prefixes[id[:3]] = true
		}
		return nil
	})
	if err != nil || len(prefixes) == 0 {
		return "", false, err
	}
	if len(prefixes) > 1 {
		return "prefix-mixed", false, nil
	}
	var prefix string
	for p := range prefixes {
		prefix = p
	}
	if prefix == o.Prefix {
		return "", false, nil
	}
	err = withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", records.CatalogLock); err != nil {
			return err
		}
		ok, why, err := metadata.AdoptPrefix(ctx, tx, l.run.Tenant, o.Name, prefix)
		if err != nil || !ok {
			reason = why
			return err
		}
		changed = true
		return metadata.BumpRevisionTx(ctx, tx, l.run.Tenant)
	})
	return reason, changed, err
}

// loadCatalog reads the tenant's catalog.
func (l *Loader) loadCatalog(ctx context.Context) (metadata.Snapshot, error) {
	var cat metadata.Snapshot
	err := withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		var err error
		cat, err = metadata.Load(ctx, tx, l.run.Tenant)
		return err
	})
	return cat, err
}

// allows reports whether reference field f may point at object.
func allows(f metadata.Field, object string) bool {
	for _, t := range f.ReferenceTo {
		if strings.EqualFold(t, object) {
			return true
		}
	}
	return false
}
