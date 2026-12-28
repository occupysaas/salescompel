package extsvc

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/openapi"
	"salescompel/internal/recordid"
)

// The tables of D105-02 are written here, always inside a transaction the
// caller opened and scoped to the tenant (salescompel.tenant_id); every
// statement also names the tenant. A name matches as the unique index does:
// lower(name COLLATE "C"). Nothing here bumps sc_catalog.revisions or
// sc_setup.revisions: extsvc can't import internal/metadata, so the caller
// bumps both in the same transaction (D105-16).

// PrefixRegistration is the id prefix of a registration row (assumed: no
// public source read names one).
const PrefixRegistration = "0XE"

// byName matches the name column against $2.
const byName = `lower(name COLLATE "C")=lower($2::text COLLATE "C")`

// Limits are the per-organization counts of S4 (D105-10). Tests lower them.
type Limits struct {
	Registrations    int
	ActiveOperations int
	TotalOperations  int
	ActiveObjects    int
	TotalObjects     int
	Properties       int
}

// DefaultLimits returns the counts of S4.
func DefaultLimits() Limits {
	return Limits{Registrations: 700, ActiveOperations: 3000, TotalOperations: 10000,
		ActiveObjects: 3000, TotalObjects: 10000, Properties: 400000}
}

// Usage is what registrations count toward the Limits.
type Usage struct {
	Registrations, Operations, ActiveOperations, Objects, ActiveObjects, Properties int
}

// Plus returns the sum of u and v.
func (u Usage) Plus(v Usage) Usage {
	return Usage{u.Registrations + v.Registrations, u.Operations + v.Operations, u.ActiveOperations + v.ActiveOperations,
		u.Objects + v.Objects, u.ActiveObjects + v.ActiveObjects, u.Properties + v.Properties}
}

// Usage is what the registration of m counts: one registration, its
// operations and Apex-defined types, the active ones (an object is active
// when an active operation or an active object's field uses it, D105-10),
// and its properties.
func (m *Model) Usage() Usage {
	u := Usage{Registrations: 1, Operations: len(m.Operations), Objects: len(m.Types), Properties: m.Properties}
	for _, o := range m.Operations {
		if o.Active {
			u.ActiveOperations++
		}
	}
	u.ActiveObjects = len((&updateCheck{old: m}).activeObjects())
	return u
}

// LimitError is a count over its limit. It holds numbers only.
type LimitError struct {
	What         string
	Count, Limit int
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("the organization would have %d %s, more than the limit of %d", e.Count, e.What, e.Limit)
}

// Check returns a *LimitError for the first count of u over its limit, in
// the order registrations, operations, active operations, objects, active
// objects, properties; nil when all fit.
func (l Limits) Check(u Usage) error {
	type count struct {
		what         string
		count, limit int
	}
	for _, c := range []count{
		{"External Service registrations", u.Registrations, l.Registrations},
		{"External Service operations", u.Operations, l.TotalOperations},
		{"active External Service operations", u.ActiveOperations, l.ActiveOperations},
		{"External Service objects", u.Objects, l.TotalObjects},
		{"active External Service objects", u.ActiveObjects, l.ActiveObjects},
		{"External Service properties", u.Properties, l.Properties},
	} {
		if c.count > c.limit {
			return &LimitError{What: c.what, Count: c.count, Limit: c.limit}
		}
	}
	return nil
}

// Stored is a registration row with its operations.
type Stored struct {
	ID, Name, Label, Description string
	// NamedCredential and ServiceBinding are "" when the column is NULL.
	NamedCredential, ServiceBinding string
	// Status, ProviderType and SystemVersion are as stored.
	Status, ProviderType string
	SystemVersion        int
	// Source is the document as deployed, Document the canonical 3.2
	// document; SourceVersion and SourceFormat are what Convert read.
	Source, Document            []byte
	SourceVersion, SourceFormat string
	Properties                  int
	// StoredFields are the stored-only elements.
	StoredFields map[string]string
	Revision     int64
	// Operations are sorted by name.
	Operations []OperationSetting
}

// Model builds the model of the stored document with its stored operations
// and service binding. Its blockers are not returned: the document passed
// them when it was stored.
func (s *Stored) Model() (*Model, error) {
	var binding map[string]string
	if s.ServiceBinding != "" {
		b, err := ParseServiceBinding(s.ServiceBinding)
		if err != nil {
			return nil, err
		}
		binding = b
	}
	active := map[string]bool{}
	for _, o := range s.Operations {
		if o.Active {
			active[o.Name] = true
		}
	}
	m, _, err := Build(Registration{Name: s.Name, NamedCredential: s.NamedCredential, ProviderType: s.ProviderType,
		SourceVersion: s.SourceVersion, Active: active, ServiceBinding: binding}, s.Document)
	return m, err
}

// Load returns the registration named name in any case, or nil.
func Load(ctx context.Context, tx pgx.Tx, tenant, name string) (*Stored, error) {
	s := &Stored{}
	var document string
	err := tx.QueryRow(ctx, `select id,name,label,coalesce(description,''),coalesce(named_credential,''),status,provider_type,system_version,
 coalesce(service_binding,''),source,source_version,source_format,document,properties,stored,revision
 from sc_setup.external_service_registrations where tenant_id=$1 and `+byName, tenant, name).Scan(
		&s.ID, &s.Name, &s.Label, &s.Description, &s.NamedCredential, &s.Status, &s.ProviderType, &s.SystemVersion,
		&s.ServiceBinding, &s.Source, &s.SourceVersion, &s.SourceFormat, &document, &s.Properties, &s.StoredFields, &s.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.Document = []byte(document)
	rows, err := tx.Query(ctx, `select name,active from sc_setup.external_service_operations where tenant_id=$1 and registration_id=$2 order by name COLLATE "C"`, tenant, s.ID)
	if err != nil {
		return nil, err
	}
	s.Operations, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (OperationSetting, error) {
		var o OperationSetting
		err := r.Scan(&o.Name, &o.Active)
		return o, err
	})
	return s, err
}

// Revision returns the revision of the registration named name in any case,
// or 0 when there is none.
func Revision(ctx context.Context, tx pgx.Tx, tenant, name string) (int64, error) {
	var rev int64
	err := tx.QueryRow(ctx, `select revision from sc_setup.external_service_registrations where tenant_id=$1 and `+byName, tenant, name).Scan(&rev)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return rev, err
}

// Usages returns what each stored registration counts toward the Limits,
// keyed by FoldName of its name. A stored document that no longer builds
// counts its registration, its operation rows and its stored properties.
// It builds every stored model, so it costs a read of every document.
func Usages(ctx context.Context, tx pgx.Tx, tenant string) (map[string]Usage, error) {
	rows, err := tx.Query(ctx, `select registration_id,name,active from sc_setup.external_service_operations where tenant_id=$1`, tenant)
	if err != nil {
		return nil, err
	}
	ops := map[string][]OperationSetting{}
	var id string
	var o OperationSetting
	if _, err = pgx.ForEachRow(rows, []any{&id, &o.Name, &o.Active}, func() error {
		ops[id] = append(ops[id], o)
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `select id,name,coalesce(named_credential,''),provider_type,source_version,coalesce(service_binding,''),document,properties
 from sc_setup.external_service_registrations where tenant_id=$1`, tenant)
	if err != nil {
		return nil, err
	}
	out := map[string]Usage{}
	var s Stored
	var document string
	_, err = pgx.ForEachRow(rows, []any{&s.ID, &s.Name, &s.NamedCredential, &s.ProviderType, &s.SourceVersion, &s.ServiceBinding, &document, &s.Properties}, func() error {
		s.Document, s.Operations = []byte(document), ops[s.ID]
		if m, err := s.Model(); err == nil && m != nil {
			out[FoldName(s.Name)] = m.Usage()
			return nil
		}
		u := Usage{Registrations: 1, Operations: len(s.Operations), Properties: s.Properties}
		for _, op := range s.Operations {
			if op.Active {
				u.ActiveOperations++
			}
		}
		out[FoldName(s.Name)] = u
		return nil
	})
	return out, err
}

// Write is one registration to store, with every operation of its model.
type Write struct {
	Tenant, User string
	// The fields of the file. "" stores NULL for Description,
	// NamedCredential and ServiceBinding (the text as deployed).
	Name, Label, Description, NamedCredential, ServiceBinding string
	// Status is StatusComplete or StatusIncomplete; SystemVersion 1 to 9.
	Status, ProviderType string
	SystemVersion        int
	// Source is the document as deployed, Document the canonical 3.2
	// document and Properties its model's count; SourceVersion and
	// SourceFormat are what Convert read.
	Source, Document            []byte
	SourceVersion, SourceFormat string
	Properties                  int
	// Notes and Warnings are conversion's and the model's; both go into the
	// notes column, the warnings marked.
	Notes, Warnings []openapi.Note
	// StoredFields are the stored-only elements.
	StoredFields map[string]string
	// Operations are every operation of the model, active as the file says.
	Operations []OperationSetting
}

// Saved says what Store did. Changed is true for a new row and whenever the
// row or its operations changed; Revision is the row's revision after it.
type Saved struct {
	ID               string
	Revision         int64
	Created, Changed bool
}

// noteRow is one entry of the notes column; warnings are marked.
type noteRow struct {
	Code    string `json:"code"`
	Pointer string `json:"pointer"`
	Text    string `json:"text"`
	Warning bool   `json:"warning,omitempty"`
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Store creates or replaces the registration w.Name (matched in any case;
// the row keeps its id and takes the new spelling) and its operation rows:
// one per operation of w.Operations, active as given; rows of operations
// no longer listed are deleted. A changed row or operation raises the row's
// revision by one; an unchanged write changes nothing. Store bumps no
// catalog or setup revision (D105-16).
func Store(ctx context.Context, tx pgx.Tx, w Write) (Saved, error) {
	var s Saved
	notes := make([]noteRow, 0, len(w.Notes)+len(w.Warnings))
	for _, n := range w.Notes {
		notes = append(notes, noteRow{Code: n.Code, Pointer: n.Pointer, Text: n.Text})
	}
	for _, n := range w.Warnings {
		notes = append(notes, noteRow{Code: n.Code, Pointer: n.Pointer, Text: n.Text, Warning: true})
	}
	stored := map[string]string{}
	for k, v := range w.StoredFields {
		stored[k] = v
	}
	values := []any{w.Name, w.Label, nullable(w.Description), nullable(w.NamedCredential), w.Status, w.ProviderType, w.SystemVersion,
		nullable(w.ServiceBinding), w.Source, w.SourceVersion, w.SourceFormat, string(w.Document), w.Properties, notes, stored}
	err := tx.QueryRow(ctx, `select id,revision from sc_setup.external_service_registrations where tenant_id=$1 and `+byName+` for update`, w.Tenant, w.Name).Scan(&s.ID, &s.Revision)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if s.ID, err = recordid.New(PrefixRegistration); err != nil {
			return s, err
		}
		args := append(append([]any{s.ID, w.Tenant}, values...), nullable(w.User))
		if err = tx.QueryRow(ctx, `insert into sc_setup.external_service_registrations(id,tenant_id,name,label,description,named_credential,status,provider_type,
 system_version,service_binding,source,source_version,source_format,document,properties,notes,stored,created_by,changed_by)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb,$17::jsonb,$18,$18) returning revision`, args...).Scan(&s.Revision); err != nil {
			return s, err
		}
		if _, err = writeOperations(ctx, tx, w.Tenant, s.ID, w.Operations); err != nil {
			return s, err
		}
		s.Created, s.Changed = true, true
		return s, nil
	case err != nil:
		return s, err
	}
	opsChanged, err := writeOperations(ctx, tx, w.Tenant, s.ID, w.Operations)
	if err != nil {
		return s, err
	}
	args := append(append([]any{w.Tenant, s.ID}, values...), nullable(w.User), opsChanged)
	err = tx.QueryRow(ctx, `update sc_setup.external_service_registrations set name=$3,label=$4,description=$5,named_credential=$6,status=$7,provider_type=$8,
 system_version=$9,service_binding=$10,source=$11,source_version=$12,source_format=$13,document=$14,properties=$15,notes=$16::jsonb,stored=$17::jsonb,
 changed_by=$18,changed_at=now(),revision=revision+1
 where tenant_id=$1 and id=$2 and ($19::bool or (name,label,description,named_credential,status,provider_type,system_version,service_binding,source,
 source_version,source_format,document,properties,notes,stored) is distinct from ($3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb,$17::jsonb))
 returning revision`, args...).Scan(&s.Revision)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return s, nil
	case err != nil:
		return s, err
	}
	s.Changed = true
	return s, nil
}

// writeOperations makes the operation rows of the registration id those of
// ops and reports whether a row was deleted, added or changed. A name whose
// case changed is deleted and added again.
func writeOperations(ctx context.Context, tx pgx.Tx, tenant, id string, ops []OperationSetting) (bool, error) {
	names := make([]string, 0, len(ops))
	active := make([]bool, 0, len(ops))
	for _, o := range ops {
		names = append(names, o.Name)
		active = append(active, o.Active)
	}
	deleted, err := tx.Exec(ctx, `delete from sc_setup.external_service_operations where tenant_id=$1 and registration_id=$2 and not (name = any($3::text[]))`, tenant, id, names)
	if err != nil {
		return false, err
	}
	written, err := tx.Exec(ctx, `insert into sc_setup.external_service_operations(tenant_id,registration_id,name,active)
 select $1,$2,u.name,u.active from unnest($3::text[],$4::bool[]) as u(name,active)
 on conflict(tenant_id,registration_id,name) do update set active=excluded.active where external_service_operations.active<>excluded.active`, tenant, id, names, active)
	if err != nil {
		return false, err
	}
	return deleted.RowsAffected() > 0 || written.RowsAffected() > 0, nil
}
