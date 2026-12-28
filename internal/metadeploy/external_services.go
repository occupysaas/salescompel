package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/credentials"
	"salescompel/internal/extsvc"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/openapi"
)

// External Service registrations (Plan 105, spec "Metadata") live in their
// own tables. Validate parses the file, converts and models the schema,
// checks the counts and the update rules; the step writes through
// extsvc.Store and bumps sc_catalog.revisions and sc_setup.revisions in the
// apply transaction (D105-16). Failures name the element, the code and the
// JSON pointer, never a value of the schema.

const externalServiceType = extsvc.MetadataType

// externalServiceLimits are the counts of D105-10; tests lower them.
var externalServiceLimits = extsvc.DefaultLimits()

// maxUpdateRefusals is the most update refusals a failure lists.
const maxUpdateRefusals = 10

// serviceState is what validate knows of the deploy's registrations: what
// each stored one counts (read once), what each one this deploy validated
// counts and which ones it deletes, keyed by extsvc.FoldName. rechecked is
// set once the apply has counted again (recheck).
type serviceState struct {
	stored    map[string]extsvc.Usage
	deploy    map[string]extsvc.Usage
	deleted   map[string]bool
	rechecked bool
}

func (s *Snapshot) serviceState(ctx context.Context) (*serviceState, error) {
	if s.services == nil {
		s.services = &serviceState{deploy: map[string]extsvc.Usage{}, deleted: map[string]bool{}}
	}
	if s.services.stored == nil {
		stored, err := extsvc.Usages(ctx, s.Tx, s.Tenant)
		if err != nil {
			return nil, err
		}
		s.services.stored = stored
	}
	return s.services, nil
}

// others is what every registration but key counts: the stored ones this
// deploy does not replace and the ones it validated.
func (st *serviceState) others(key string) extsvc.Usage {
	var u extsvc.Usage
	for k, v := range st.stored {
		if _, replaced := st.deploy[k]; k != key && !replaced {
			u = u.Plus(v)
		}
	}
	for k, v := range st.deploy {
		if k != key {
			u = u.Plus(v)
		}
	}
	return u
}

// recheck counts again, in the apply's transaction, what validate counted:
// the registrations in the table now that this deploy neither replaces nor
// deletes, and every one it validated. The conversion of registrations
// stored before Plan 105 runs outside the deploy queue (import load, the
// worker's start) and can add rows between validate and apply; it takes the
// catalog lock that the apply holds, so what the apply reads stays (G105-20).
// The first registration applied counts for the whole deploy.
func (st *serviceState) recheck(ctx context.Context, tx pgx.Tx, tenant string) error {
	if st.rechecked {
		return nil
	}
	stored, err := extsvc.Usages(ctx, tx, tenant)
	if err != nil {
		return err
	}
	var u extsvc.Usage
	for k, v := range stored {
		if _, replaced := st.deploy[k]; !replaced && !st.deleted[k] {
			u = u.Plus(v)
		}
	}
	for _, v := range st.deploy {
		u = u.Plus(v)
	}
	if err := externalServiceLimits.Check(u); err != nil {
		return contract.Invalid("FIELD_INTEGRITY_EXCEPTION", "In field: schema - "+err.Error())
	}
	st.rechecked = true
	return nil
}

// namedCredentialKnown reports a Named Credential this deploy validated, or
// one in the table that it has not deleted.
func (s *Snapshot) namedCredentialKnown(ctx context.Context, name string) (bool, error) {
	st := s.credState()
	key := credentials.FoldName(name)
	if _, ok := st.named[key]; ok {
		return true, nil
	}
	if st.deletedNamed[key] {
		return false, nil
	}
	return credentials.NamedExists(ctx, s.Tx, s.Tenant, name)
}

// at writes a JSON pointer for a message; the root is named.
func at(pointer string) string {
	if pointer == "" {
		return "the document root"
	}
	return pointer
}

// schemaRefusal is the failure of a schema Convert refused.
func schemaRefusal(err error) string {
	var oe *openapi.Error
	if errors.As(err, &oe) {
		return fmt.Sprintf("In field: schema - %s at %s", oe.Code, at(oe.Pointer))
	}
	return "In field: schema - the schema could not be read"
}

// blockerRefusal is the failure of the first blocker, with the count of the
// others.
func blockerRefusal(blockers []openapi.Blocker) string {
	b := blockers[0]
	where := "of the schema"
	if b.Document {
		where = "of the converted document"
	}
	text := fmt.Sprintf("In field: schema - %s at %s %s", b.Code, at(b.Pointer), where)
	if n := len(blockers) - 1; n > 0 {
		text += fmt.Sprintf(" (and %d more)", n)
	}
	return text
}

// updateRefusal lists the update rules a redeploy breaks, by code and the
// names of the operation, object and property.
func updateRefusal(name string, refusals []extsvc.Refusal) string {
	parts := make([]string, 0, min(len(refusals), maxUpdateRefusals))
	for _, r := range refusals[:min(len(refusals), maxUpdateRefusals)] {
		parts = append(parts, strings.TrimPrefix(r.Error(), "extsvc: update refused "))
	}
	text := "In field: schema - the update of " + name + " is refused: " + strings.Join(parts, "; ")
	if n := len(refusals) - maxUpdateRefusals; n > 0 {
		text += fmt.Sprintf(" (and %d more)", n)
	}
	return text
}

// noteWarning is the deploy warning of a conversion or model warning.
func noteWarning(c mdapi.Component, n openapi.Note) mdapi.DeployMessage {
	if n.Pointer == "" {
		return warning(c, fmt.Sprintf("schema: %s (%s)", n.Text, n.Code))
	}
	return warning(c, fmt.Sprintf("schema: %s (%s at %s)", n.Text, n.Code, n.Pointer))
}

func changedSinceValidated(name string) error {
	return contract.Invalid("FIELD_INTEGRITY_EXCEPTION", externalServiceType+" "+name+" changed after this deploy was validated. Deploy it again.")
}

// externalService validates one registration: the file, its Named
// Credential, the schema's size, parse and conversion, the model, the
// counts with this deploy, and the update rules against the stored model.
// The first error fails the component; warnings join a successful one.
func externalService(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	md, err := extsvc.ParseMetadata(c.FullName, c.Node)
	if err != nil {
		return failure(c, err.Error())
	}
	known, err := s.namedCredentialKnown(ctx, md.NamedCredential)
	if err != nil {
		return failure(c, err.Error())
	}
	if !known {
		return failure(c, missing("namedCredential", "NamedCredential", md.NamedCredential).Error())
	}
	sc, fault := convertService(md, nil)
	if fault != nil {
		return failure(c, fault.message)
	}
	model := sc.model
	st, err := s.serviceState(ctx)
	if err != nil {
		return failure(c, err.Error())
	}
	key := extsvc.FoldName(md.Name)
	usage := model.Usage()
	if err := externalServiceLimits.Check(st.others(key).Plus(usage)); err != nil {
		return failure(c, "In field: schema - "+err.Error())
	}
	prev, err := extsvc.Load(ctx, s.Tx, s.Tenant, md.Name)
	if err != nil {
		return failure(c, err.Error())
	}
	var revision int64
	if prev != nil {
		revision = prev.Revision
		// A stored document this build can't model protects nothing: the
		// catalog leaves such a registration out (Task 15).
		if old, err := prev.Model(); err == nil && old != nil {
			if refusals := extsvc.CheckUpdate(old, model); len(refusals) > 0 {
				return failure(c, updateRefusal(md.Name, refusals))
			}
		}
	}
	st.deploy[key] = usage
	s.addService(prev, md, model)
	w := serviceWrite(s.Tenant, s.User, md, sc)
	var ms []mdapi.DeployMessage
	for _, n := range w.Warnings {
		ms = append(ms, noteWarning(c, n))
	}
	for _, name := range md.Ignored {
		ms = append(ms, warning(c, "The element "+name+" is not read by SalesCompel and was not stored."))
	}
	tenant := s.Tenant
	return ms, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		if err := st.recheck(ctx, tx, tenant); err != nil {
			return false, false, err
		}
		return applyExternalService(ctx, tx, c, w, revision)
	}}
}

// addService puts a validated registration into the deploy's catalog, so a
// flow of the same bundle (ranked after it) compiles against its model
// (D105-15). As the catalog load does, a registration that isn't Complete
// offers no active operation. The ID is the stored row's, "" for a new one;
// the revision after the apply isn't known while validating (an unchanged
// write keeps it), so it is 0. The map is copied, never changed in place.
func (s *Snapshot) addService(prev *extsvc.Stored, md *extsvc.Metadata, model *extsvc.Model) {
	svc := metadata.ExternalService{Name: md.Name, NamedCredential: md.NamedCredential, Status: md.Status,
		ProviderType: md.ProviderType, Model: model}
	if prev != nil {
		svc.ID = prev.ID
	}
	if md.Status != extsvc.StatusComplete {
		inactive := *model
		inactive.Operations = slices.Clone(model.Operations)
		for i := range inactive.Operations {
			inactive.Operations[i].Active = false
		}
		svc.Model = &inactive
	}
	services := maps.Clone(s.ExternalServices)
	if services == nil {
		services = map[string]metadata.ExternalService{}
	}
	services[extsvc.FoldName(md.Name)] = svc
	s.ExternalServices = services
}

// applyExternalService writes the registration validated at revision (0:
// none), drops the bytes stored under its name before this plan, and bumps
// both revisions when anything changed (D105-16). Its Named Credential must
// still exist: the apply holds the credential lock (lockCredentials), so a
// Setup delete has either committed, and is seen here, or waits and then
// finds this registration naming it.
func applyExternalService(ctx context.Context, tx pgx.Tx, c mdapi.Component, w extsvc.Write, revision int64) (bool, bool, error) {
	current, err := extsvc.Revision(ctx, tx, w.Tenant, w.Name)
	if err != nil {
		return false, false, err
	}
	if current != revision {
		return false, false, changedSinceValidated(w.Name)
	}
	if w.NamedCredential != "" {
		known, err := credentials.NamedExists(ctx, tx, w.Tenant, w.NamedCredential)
		if err != nil {
			return false, false, err
		}
		if !known {
			return false, false, contract.Invalid("FIELD_INTEGRITY_EXCEPTION", missing("namedCredential", "NamedCredential", w.NamedCredential).Error())
		}
	}
	saved, err := extsvc.Store(ctx, tx, w)
	if err != nil {
		return false, false, err
	}
	dropped, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3)", w.Tenant, c.Type, c.FullName)
	if err != nil {
		return false, false, err
	}
	changed := saved.Changed || dropped.RowsAffected() > 0
	if changed {
		if err := metadata.BumpRevisionTx(ctx, tx, w.Tenant); err != nil {
			return false, false, err
		}
		if err := bumpSetupRevision(ctx, tx, w.Tenant); err != nil {
			return false, false, err
		}
	}
	return changed, saved.Created, nil
}
