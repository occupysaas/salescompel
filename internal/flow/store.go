package flow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// Every function here runs in the caller's transaction (metadata.OwnerTx for
// writes) and takes the tenant from its salescompel.tenant_id setting. The
// tenant is named in each statement as well, so a session that bypasses
// row-level security still sees one tenant.
const tenant = `nullif(current_setting('salescompel.tenant_id',true),'')`

const (
	definitionPrefix = "300"
	versionPrefix    = "301"
)

var (
	ErrNoSuchFlow       = errors.New("no such flow")
	ErrNoSuchVersion    = errors.New("no such version")
	ErrNoDefinitionFile = errors.New("no flow definition file")
	ErrActive           = errors.New("the flow has an active version")
)

// Definition is one flow. Latest is its highest version number, 0 when it has
// none (a definition file deployed for a flow that has no versions).
// ProcessType and TriggerType are the latest version's, "" when it has none.
type Definition struct {
	ID, APIName, Label, Description string
	ActiveVersion                   *int
	Latest                          int
	ProcessType, TriggerType        string
	DefinitionFile                  []byte
	CreatedAt                       time.Time
}

// Version is one numbered version with the fields parsed at deploy.
type Version struct {
	APIName                                                              string // populated by ListActiveScreens for the record menu
	ID, DefinitionID                                                     string
	Number                                                               int
	Content                                                              []byte
	SHA256, DeclaredStatus, Label, Description, ProcessType              string
	TriggerType, RecordTriggerType, TriggerObject, RunInMode, APIVersion string
	TriggerOrder                                                         *int
	DeployedBy                                                           string
	DeployedAt                                                           time.Time
}

// Label and Description are the definition file's, else the latest
// version's, as FlowDefinitionView reports them.
const definitionColumns = `d.id,d.api_name,
 coalesce(d.label,(SELECT v.label FROM sc_catalog.flow_versions v WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id
 ORDER BY v.version_number DESC LIMIT 1),''),
 coalesce(d.description,(SELECT v.description FROM sc_catalog.flow_versions v WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id
 ORDER BY v.version_number DESC LIMIT 1),''),d.active_version,
 coalesce((SELECT max(v.version_number) FROM sc_catalog.flow_versions v WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id),0),
 coalesce((SELECT v.process_type FROM sc_catalog.flow_versions v WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id
 ORDER BY v.version_number DESC LIMIT 1),''),
 coalesce((SELECT v.trigger_type FROM sc_catalog.flow_versions v WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id
 ORDER BY v.version_number DESC LIMIT 1),''),
 d.definition_file,d.created_at`

func scanDefinition(row pgx.Row) (Definition, error) {
	var d Definition
	err := row.Scan(&d.ID, &d.APIName, &d.Label, &d.Description, &d.ActiveVersion, &d.Latest, &d.ProcessType, &d.TriggerType,
		&d.DefinitionFile, &d.CreatedAt)
	return d, err
}

const versionColumns = `id,definition_id,version_number,content,sha256,coalesce(declared_status,''),coalesce(label,''),
 coalesce(description,''),coalesce(process_type,''),coalesce(trigger_type,''),coalesce(record_trigger_type,''),
 coalesce(trigger_object,''),coalesce(run_in_mode,''),coalesce(api_version,''),trigger_order,deployed_by,deployed_at`

func scanVersion(row pgx.Row) (Version, error) {
	var v Version
	err := v.scan(row)
	return v, err
}

func (v *Version) scan(row pgx.Row, extra ...any) error {
	fields := []any{&v.ID, &v.DefinitionID, &v.Number, &v.Content, &v.SHA256, &v.DeclaredStatus, &v.Label, &v.Description,
		&v.ProcessType, &v.TriggerType, &v.RecordTriggerType, &v.TriggerObject, &v.RunInMode, &v.APIVersion,
		&v.TriggerOrder, &v.DeployedBy, &v.DeployedAt}
	return row.Scan(append(fields, extra...)...)
}

// Get returns a flow and its versions in number order; found is false when no
// flow has that name (names match without regard to case).
func Get(ctx context.Context, tx pgx.Tx, apiName string) (Definition, []Version, bool, error) {
	d, found, err := definition(ctx, tx, apiName, "")
	if err != nil || !found {
		return d, nil, found, err
	}
	rows, err := tx.Query(ctx, `SELECT `+versionColumns+` FROM sc_catalog.flow_versions
 WHERE tenant_id=`+tenant+` AND definition_id=$1 ORDER BY version_number`, d.ID)
	if err != nil {
		return d, nil, true, err
	}
	versions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Version, error) { return scanVersion(row) })
	return d, versions, true, err
}

// List returns every flow of the tenant by name.
func List(ctx context.Context, tx pgx.Tx) ([]Definition, error) {
	rows, err := tx.Query(ctx, `SELECT `+definitionColumns+` FROM sc_catalog.flow_definitions d
 WHERE d.tenant_id=`+tenant+` ORDER BY lower(d.api_name COLLATE "C") COLLATE "C",d.api_name COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Definition, error) { return scanDefinition(row) })
}

// definition reads one flow, with lock "" or " FOR UPDATE".
func definition(ctx context.Context, tx pgx.Tx, apiName, lock string) (Definition, bool, error) {
	d, err := scanDefinition(tx.QueryRow(ctx, `SELECT `+definitionColumns+` FROM sc_catalog.flow_definitions d
 WHERE d.tenant_id=`+tenant+` AND lower(d.api_name COLLATE "C")=lower($1 COLLATE "C")`+lock, apiName))
	if errors.Is(err, pgx.ErrNoRows) {
		return d, false, nil
	}
	return d, err == nil, err
}

// ensureDefinition locks the flow, creating it when it does not exist.
func ensureDefinition(ctx context.Context, tx pgx.Tx, apiName string) (Definition, error) {
	d, found, err := definition(ctx, tx, apiName, " FOR UPDATE")
	if err != nil || found {
		return d, err
	}
	id, err := recordid.New(definitionPrefix)
	if err != nil {
		return d, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name) VALUES(`+tenant+`,$1,$2)`, id, apiName); err != nil {
		return d, err
	}
	d, _, err = definition(ctx, tx, apiName, " FOR UPDATE")
	return d, err
}

func digest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// latestDigest returns the highest version's sha256, "" when there is none.
func latestDigest(ctx context.Context, tx pgx.Tx, d Definition) (string, error) {
	if d.Latest == 0 {
		return "", nil
	}
	var sum string
	err := tx.QueryRow(ctx, `SELECT sha256 FROM sc_catalog.flow_versions WHERE tenant_id=`+tenant+`
 AND definition_id=$1 AND version_number=$2`, d.ID, d.Latest).Scan(&sum)
	return sum, err
}

// AddVersion stores a deploy of a bare name: bytes equal to the latest
// version's change nothing, other bytes become version latest + 1. The first
// version creates the flow.
func AddVersion(ctx context.Context, tx pgx.Tx, apiName string, content []byte, by string) (n int, changed bool, err error) {
	d, err := ensureDefinition(ctx, tx, apiName)
	if err != nil {
		return 0, false, err
	}
	sum, err := latestDigest(ctx, tx, d)
	if err != nil {
		return 0, false, err
	}
	if sum == digest(content) {
		return d.Latest, false, nil
	}
	return d.Latest + 1, true, insertVersion(ctx, tx, d.ID, d.Latest+1, content, by)
}

// PutVersion stores a deploy of X-n: n = latest + 1 creates version n (the
// first one creates the flow), and an existing inactive n gets the new bytes.
// Bytes equal to version n's change nothing, also when n is active.
// A version with waiting actions or saved runs keeps its bytes (ErrWaiting,
// ErrSavedRuns).
// Validate refuses every other case first, so here it is an error.
func PutVersion(ctx context.Context, tx pgx.Tx, apiName string, n int, content []byte, by string) error {
	d, err := ensureDefinition(ctx, tx, apiName)
	if err != nil {
		return err
	}
	if n == d.Latest+1 {
		return insertVersion(ctx, tx, d.ID, n, content, by)
	}
	var same bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sc_catalog.flow_versions WHERE tenant_id=`+tenant+`
 AND definition_id=$1 AND version_number=$2 AND sha256=$3)`, d.ID, n, digest(content)).Scan(&same); err != nil || same {
		return err
	}
	if d.ActiveVersion != nil && *d.ActiveVersion == n {
		return fmt.Errorf("flow %s: version %d is active and can't be replaced", d.APIName, n)
	}
	if err = refuseUsed(ctx, tx, apiName, n); err != nil {
		return err
	}
	p, perr := Parse(content)
	f := fields(p, perr)
	tag, err := tx.Exec(ctx, `UPDATE sc_catalog.flow_versions SET content=$3,sha256=$4,declared_status=$5,label=$6,
 description=$7,process_type=$8,trigger_type=$9,record_trigger_type=$10,trigger_object=$11,trigger_order=$12,
 run_in_mode=$13,api_version=$14,deployed_by=$15,deployed_at=now()
 WHERE tenant_id=`+tenant+` AND definition_id=$1 AND version_number=$2`,
		append([]any{d.ID, n, content, digest(content)}, append(f, by)...)...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("flow %s: %w %d", d.APIName, ErrNoSuchVersion, n)
	}
	return nil
}

// fields lists the parsed columns in table order, null where the file does
// not carry them or does not parse, as the migration stores them.
func fields(p Parsed, err error) []any {
	if err != nil {
		return make([]any, 10)
	}
	null := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	return []any{null(p.Status), null(p.Label), null(p.Description), null(p.ProcessType), null(p.TriggerType),
		null(p.RecordTriggerType), null(p.TriggerObject), p.TriggerOrder, null(p.RunInMode), null(p.APIVersion)}
}

func insertVersion(ctx context.Context, tx pgx.Tx, definitionID string, n int, content []byte, by string) error {
	id, err := recordid.New(versionPrefix)
	if err != nil {
		return err
	}
	p, perr := Parse(content)
	_, err = tx.Exec(ctx, `INSERT INTO sc_catalog.flow_versions(tenant_id,id,definition_id,version_number,content,sha256,
 declared_status,label,description,process_type,trigger_type,record_trigger_type,trigger_object,trigger_order,
 run_in_mode,api_version,deployed_by) VALUES(`+tenant+`,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		append([]any{id, definitionID, n, content, digest(content)}, append(fields(p, perr), by)...)...)
	return err
}

// DeleteVersion deletes version n. Deleting the active version fails with the
// foreign key violation of flow_definitions_active_version, and one with
// waiting actions or saved runs with ErrWaiting or ErrSavedRuns. A flow left
// with no versions and no definition file is deleted as well.
func DeleteVersion(ctx context.Context, tx pgx.Tx, apiName string, n int) error {
	d, found, err := definition(ctx, tx, apiName, " FOR UPDATE")
	if err != nil {
		return err
	}
	if !found {
		return ErrNoSuchFlow
	}
	if err = refuseUsed(ctx, tx, apiName, n); err != nil {
		return err
	}
	if err = dropFailedItems(ctx, tx, d.ID, n); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM sc_catalog.flow_versions WHERE tenant_id=`+tenant+`
 AND definition_id=$1 AND version_number=$2`, d.ID, n)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoSuchVersion
	}
	return dropIfEmpty(ctx, tx, d.ID)
}

// DeleteFlow deletes every version of a flow that has no active version and
// no waiting actions or saved runs (ErrWaiting, ErrSavedRuns). A stored
// definition file stays, as a FlowDefinition component of its own.
func DeleteFlow(ctx context.Context, tx pgx.Tx, apiName string) error {
	d, found, err := definition(ctx, tx, apiName, " FOR UPDATE")
	if err != nil {
		return err
	}
	if !found || d.Latest == 0 {
		return ErrNoSuchFlow
	}
	if d.ActiveVersion != nil {
		return ErrActive
	}
	if err = refuseUsed(ctx, tx, apiName, 0); err != nil {
		return err
	}
	if err = dropFailedItems(ctx, tx, d.ID, 0); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM sc_catalog.flow_versions WHERE tenant_id=`+tenant+` AND definition_id=$1`, d.ID); err != nil {
		return err
	}
	return dropIfEmpty(ctx, tx, d.ID)
}

// PutDefinitionFile stores a .flowDefinition file as deployed, with its
// masterLabel and description (also when its activeVersionNumber is no
// number, as the migration keeps them), creating the flow when it does not
// exist. It never activates anything: the caller decides on
// activeVersionNumber.
func PutDefinitionFile(ctx context.Context, tx pgx.Tx, apiName string, content []byte) error {
	d, err := ensureDefinition(ctx, tx, apiName)
	if err != nil {
		return err
	}
	var label, description any
	if f, err := ParseDefinition(content); err == nil || errors.Is(err, ErrActiveVersionNumber) {
		if f.Label != "" {
			label = f.Label
		}
		if f.Description != "" {
			description = f.Description
		}
	}
	_, err = tx.Exec(ctx, `UPDATE sc_catalog.flow_definitions SET definition_file=$2,definition_sha256=$3,label=$4,description=$5
 WHERE tenant_id=`+tenant+` AND id=$1`, d.ID, content, digest(content), label, description)
	return err
}

// DeleteDefinitionFile removes only the stored file (and the label and
// description it gave); the versions and the active version stay.
func DeleteDefinitionFile(ctx context.Context, tx pgx.Tx, apiName string) error {
	d, found, err := definition(ctx, tx, apiName, " FOR UPDATE")
	if err != nil {
		return err
	}
	if !found || d.DefinitionFile == nil {
		return ErrNoDefinitionFile
	}
	if _, err = tx.Exec(ctx, `UPDATE sc_catalog.flow_definitions SET definition_file=NULL,definition_sha256=NULL,label=NULL,description=NULL
 WHERE tenant_id=`+tenant+` AND id=$1`, d.ID); err != nil {
		return err
	}
	return dropIfEmpty(ctx, tx, d.ID)
}

func dropIfEmpty(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `DELETE FROM sc_catalog.flow_definitions d WHERE d.tenant_id=`+tenant+` AND d.id=$1
 AND d.definition_file IS NULL AND NOT EXISTS(SELECT 1 FROM sc_catalog.flow_versions v WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id)`, id)
	return err
}
