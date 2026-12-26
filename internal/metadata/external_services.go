package metadata

import (
	"context"
	"errors"
	"log"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/extsvc"
)

// ExternalService is one registration as a flow sees it (D105-03): the row's
// own fields, read on every load, and the model of its stored document.
type ExternalService struct {
	ID, Name, NamedCredential, Status, ProviderType string
	Revision                                        int64
	// Model is shared through the model cache with other snapshots and
	// goroutines: read-only.
	Model *extsvc.Model
}

// fetchDocument reads the canonical document of one version of a
// registration, named by its revision and its row's xmin; pgx.ErrNoRows when
// the row is gone or has changed.
// The catalog load reads a document only when the cache misses. Tests
// replace it to count the reads.
var fetchDocument = func(ctx context.Context, tx pgx.Tx, tenant, id string, revision, row int64) ([]byte, error) {
	var doc string
	err := tx.QueryRow(ctx, "SELECT document FROM sc_setup.external_service_registrations WHERE tenant_id=$1 AND id=$2 AND revision=$3 AND xmin::text::bigint=$4",
		tenant, id, revision, row).Scan(&doc)
	return []byte(doc), err
}

// logBuildFailure reports a registration whose model doesn't build. It names
// the registration by its id only and never quotes the error, the document
// or any value of it. Tests replace it to count the reports.
var logBuildFailure = func(tenant, id string, revision int64) {
	log.Printf("External Service registration %s revision %d of tenant %s doesn't build; flows can't use it", id, revision, tenant)
}

// serviceRow is a registration row as the catalog load reads it.
type serviceRow struct {
	svc                    ExternalService
	binding, sourceVersion string
	// row is the row's xmin: see modelKey.
	row int64
	// active names the operations stored active.
	active []string
}

// loadExternalServices adds the tenant's registrations to out, each with its
// model from c or, on a miss, built from its document and put into c. The
// row and its active operations come from one statement, so they belong to
// the version the model is cached under; the document is read by that
// version. A registration whose model doesn't build is left out and logged
// when its failure is cached; the cached failure keeps later loads from
// logging it again until the entry is replaced or evicted. A database error
// fails the load.
func loadExternalServices(ctx context.Context, tx pgx.Tx, out *Snapshot, c *modelCache) error {
	rows, err := tx.Query(ctx, `SELECT r.id,r.name,r.revision,r.status,r.provider_type,coalesce(r.named_credential,''),coalesce(r.service_binding,''),r.source_version,r.xmin::text::bigint,
 coalesce((SELECT array_agg(o.name ORDER BY o.name) FROM sc_setup.external_service_operations o WHERE o.tenant_id=$1 AND o.registration_id=r.id AND o.active),'{}'::varchar[])
 FROM sc_setup.external_service_registrations r WHERE r.tenant_id=$1`, out.Tenant)
	if err != nil {
		return err
	}
	regs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (serviceRow, error) {
		var s serviceRow
		err := r.Scan(&s.svc.ID, &s.svc.Name, &s.svc.Revision, &s.svc.Status, &s.svc.ProviderType, &s.svc.NamedCredential,
			&s.binding, &s.sourceVersion, &s.row, &s.active)
		return s, err
	})
	if err != nil {
		return err
	}
	for _, s := range regs {
		key := modelKey{tenant: out.Tenant, id: s.svc.ID, revision: s.svc.Revision, row: s.row}
		entry, ok := c.get(key)
		if !ok {
			var found bool
			if entry, found, err = buildService(ctx, tx, out.Tenant, s); err != nil {
				return err
			}
			if !found {
				continue // changed since the row was read: not this snapshot's
			}
			c.put(key, entry)
			if entry.model == nil {
				logBuildFailure(out.Tenant, s.svc.ID, s.svc.Revision)
			}
		}
		if entry.model == nil {
			continue
		}
		s.svc.Model = entry.model
		if out.ExternalServices == nil {
			out.ExternalServices = make(map[string]ExternalService, len(regs))
		}
		out.ExternalServices[extsvc.FoldName(s.svc.Name)] = s.svc
	}
	return nil
}

// buildService builds the model of s from its stored document. found is
// false when the row is no longer the version s read. A service binding or a
// document that doesn't build gives an entry without a model; Build's
// blockers are ignored, as the document passed them when it was stored. An
// Incomplete registration (or any status but Complete) has no active
// operation.
func buildService(ctx context.Context, tx pgx.Tx, tenant string, s serviceRow) (entry modelEntry, found bool, err error) {
	reg := extsvc.Registration{Name: s.svc.Name, NamedCredential: s.svc.NamedCredential, ProviderType: s.svc.ProviderType,
		SourceVersion: s.sourceVersion, Active: map[string]bool{}}
	if s.svc.Status == extsvc.StatusComplete {
		for _, name := range s.active {
			reg.Active[name] = true
		}
	}
	if s.binding != "" {
		if reg.ServiceBinding, err = extsvc.ParseServiceBinding(s.binding); err != nil {
			return modelEntry{}, true, nil
		}
	}
	doc, err := fetchDocument(ctx, tx, tenant, s.svc.ID, s.svc.Revision, s.row)
	if errors.Is(err, pgx.ErrNoRows) {
		return modelEntry{}, false, nil
	}
	if err != nil {
		return modelEntry{}, false, err
	}
	model, _, err := extsvc.Build(reg, doc)
	if err != nil || model == nil {
		return modelEntry{}, true, nil
	}
	return modelEntry{model: model}, true, nil
}
