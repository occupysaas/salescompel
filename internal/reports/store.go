package reports

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/contract"
	"salescompel/internal/jsonstrict"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
)

type Report struct {
	ID               string     `json:"id"`
	DeveloperName    string     `json:"developerName"`
	Label            string     `json:"label"`
	Description      string     `json:"description"`
	Folder           string     `json:"folder"`
	OwnerID          string     `json:"ownerId"`
	OwnedByMe        bool       `json:"ownedByMe"`
	CanEdit          bool       `json:"canEdit"`
	Definition       Definition `json:"definition"`
	LastModifiedDate time.Time  `json:"lastModifiedDate"`
	LastRunDate      *time.Time `json:"lastRunDate"`
	HiddenPaths      []string   `json:"hiddenPaths,omitempty"`
}

const selection = `id,developer_name,label,description,folder,owner_user_id,definition,last_modified_date,last_run_date`

func missing() error { return contract.Problem(404, "NOT_FOUND", "Report not found") }
func denied() error {
	return contract.Problem(403, "INSUFFICIENT_ACCESS", "Insufficient access to report")
}

// DecodeDefinition supplies defaults while retaining an explicit false.
// HTTP callers must use this decoder for submitted definitions too.
// spec: rpt-01
func DecodeDefinition(raw []byte) (Definition, error) {
	return decodeDefinition(raw, true)
}

func decodeDefinition(raw []byte, strict bool) (Definition, error) {
	var d Definition
	var presence struct {
		ShowDetails *bool `json:"showDetails"`
	}
	decode := json.Unmarshal
	if strict {
		decode = jsonstrict.Decode
	}
	if e := decode(raw, &d); e != nil {
		return d, e
	}
	if e := json.Unmarshal(raw, &presence); e != nil {
		return d, e
	}
	if d.Format == "Summary" && presence.ShowDetails == nil {
		d.ShowDetails = true
	}
	return d, nil
}
func scan(row pgx.Row, p policy.Principal) (Report, error) {
	var r Report
	var raw []byte
	e := row.Scan(&r.ID, &r.DeveloperName, &r.Label, &r.Description, &r.Folder, &r.OwnerID, &raw, &r.LastModifiedDate, &r.LastRunDate)
	if errors.Is(e, pgx.ErrNoRows) {
		return r, missing()
	}
	if e != nil {
		return r, e
	}
	r.Definition, e = decodeDefinition(raw, false)
	r.OwnedByMe = r.OwnerID == p.User
	r.CanEdit = canEdit(p, r)
	return r, e
}

// spec: fld-02, fld-03, rpt-08
func List(ctx context.Context, db pgx.Tx, p policy.Principal, folder, q string) ([]Report, error) {
	if folder == "" {
		folder = "All"
	}
	if folder != "All" && folder != "Private" && folder != "Public" {
		return nil, integrity("folder")
	}
	out := []Report{}
	if !p.Perms.System().RunReports {
		return out, nil
	}
	rows, e := db.Query(ctx, `SELECT `+selection+` FROM sc_ui.reports WHERE tenant_id=$1 AND (folder='Public' OR owner_user_id=$2) AND ($3='All' OR folder=$3) AND (strpos(lower(label),lower($4))>0 OR strpos(lower(developer_name),lower($4))>0) ORDER BY label,id`, p.Tenant, p.User, folder, q)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		r, e := scan(rows, p)
		if e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func load(ctx context.Context, db pgx.Tx, p policy.Principal, id string, lock bool) (Report, error) {
	if !p.Perms.System().RunReports {
		return Report{}, missing()
	}
	id, e := recordid.Normalize("00O", id)
	if e != nil {
		return Report{}, missing()
	}
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	return scan(db.QueryRow(ctx, `SELECT `+selection+` FROM sc_ui.reports WHERE tenant_id=$1 AND id=$2 AND (folder='Public' OR owner_user_id=$3)`+suffix, p.Tenant, id, p.User), p)
}

// LoadForRun returns the stored definition after applying Get's visibility rule.
// This unredacted result is for execution only, never presentation.
// spec: dsh-02, fld-02
func LoadForRun(ctx context.Context, db pgx.Tx, p policy.Principal, id string) (Report, error) {
	return load(ctx, db, p, id, false)
}

func Get(ctx context.Context, db pgx.Tx, p policy.Principal, snap metadata.Snapshot, id string) (Report, error) {
	r, e := load(ctx, db, p, id, false)
	if e != nil {
		return r, e
	}
	Redact(snap, p, &r)
	return r, nil
}

var developerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,79}$`)

func validateStored(snap metadata.Snapshot, r Report) ([]Path, error) {
	if !developerName.MatchString(r.DeveloperName) || strings.TrimSpace(r.Label) == "" || utf8.RuneCountInString(r.Label) > 80 || strings.ContainsRune(r.Label, 0) || strings.ContainsRune(r.Description, 0) {
		return nil, integrity("name or label")
	}
	if r.Folder != "Private" && r.Folder != "Public" {
		return nil, integrity("folder")
	}
	return Validate(snap, r.Definition)
}
func storeError(e error) error {
	var pg *pgconn.PgError
	if errors.As(e, &pg) && pg.Code == "23505" {
		return integrity("developer name")
	}
	return e
}

// spec: rpt-02, rpt-07, fld-02, fld-03
func Create(ctx context.Context, db pgx.Tx, p policy.Principal, snap metadata.Snapshot, r Report) (string, error) {
	if r.Folder == "" {
		r.Folder = "Private"
	}
	if !canCreate(p, r.Folder) {
		return "", denied()
	}
	paths, e := validateStored(snap, r)
	if e != nil {
		return "", e
	}
	base, _ := snap.Object(r.Definition.Object)
	if !p.Perms.Object(base.Name).Read {
		return "", denied()
	}
	id, e := recordid.New("00O")
	if e != nil {
		return "", e
	}
	raw, e := json.Marshal(r.Definition)
	if e != nil {
		return "", e
	}
	_, e = db.Exec(ctx, `INSERT INTO sc_ui.reports(tenant_id,id,developer_name,label,description,object_id,format,definition,folder,owner_user_id,created_by_id,last_modified_by_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10,$10)`, p.Tenant, id, r.DeveloperName, r.Label, r.Description, base.ID, r.Definition.Format, raw, r.Folder, p.User)
	if e != nil {
		return "", storeError(e)
	}
	e = indexObjects(ctx, db, p.Tenant, id, base.ID, r.Definition.ObjectIDs(paths))
	return id, e
}
func indexObjects(ctx context.Context, db pgx.Tx, tenant, id, base string, ids []string) error {
	if _, e := db.Exec(ctx, `DELETE FROM sc_ui.report_objects WHERE tenant_id=$1 AND report_id=$2`, tenant, id); e != nil {
		return e
	}
	for _, oid := range append(ids, base) {
		if _, e := db.Exec(ctx, `INSERT INTO sc_ui.report_objects(tenant_id,report_id,object_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, tenant, id, oid); e != nil {
			return e
		}
	}
	return nil
}

// spec: rpt-07, fld-02
func Update(ctx context.Context, db pgx.Tx, p policy.Principal, snap metadata.Snapshot, id string, r Report) error {
	old, e := load(ctx, db, p, id, true)
	if e != nil {
		return e
	}
	if r.Folder == "" {
		r.Folder = old.Folder
	}
	if !canMove(p, old, r.Folder) {
		return denied()
	}
	if !strings.EqualFold(r.Definition.Object, old.Definition.Object) {
		base, e := snap.Object(r.Definition.Object)
		if e != nil {
			return integrity("object")
		}
		if !p.Perms.Object(base.Name).Read {
			return denied()
		}
	}
	r.Definition = keepHidden(snap, p, old.Definition, r.Definition)
	paths, e := validateStored(snap, r)
	if e != nil {
		return e
	}
	base, _ := snap.Object(r.Definition.Object)
	raw, e := json.Marshal(r.Definition)
	if e != nil {
		return e
	}
	_, e = db.Exec(ctx, `UPDATE sc_ui.reports SET developer_name=$3,label=$4,description=$5,folder=$6,object_id=$7,format=$8,definition=$9,last_modified_by_id=$10,last_modified_date=now() WHERE tenant_id=$1 AND id=$2`, p.Tenant, old.ID, r.DeveloperName, r.Label, r.Description, r.Folder, base.ID, r.Definition.Format, raw, p.User)
	if e != nil {
		return storeError(e)
	}
	return indexObjects(ctx, db, p.Tenant, old.ID, base.ID, r.Definition.ObjectIDs(paths))
}

// spec: fld-02, rpt-07, dsh-02
func Delete(ctx context.Context, db pgx.Tx, p policy.Principal, id string) error {
	r, e := load(ctx, db, p, id, true)
	if e != nil {
		return e
	}
	if !canEdit(p, r) {
		return denied()
	}
	if _, e = db.Exec(ctx, `DELETE FROM sc_ui.report_objects WHERE tenant_id=$1 AND report_id=$2`, p.Tenant, r.ID); e != nil {
		return e
	}
	_, e = db.Exec(ctx, `DELETE FROM sc_ui.reports WHERE tenant_id=$1 AND id=$2`, p.Tenant, r.ID)
	return e
}
func MarkRun(ctx context.Context, db pgx.Tx, p policy.Principal, id string) error {
	r, e := load(ctx, db, p, id, false)
	if e != nil {
		return e
	}
	_, e = db.Exec(ctx, `UPDATE sc_ui.reports SET last_run_date=now() WHERE tenant_id=$1 AND id=$2`, p.Tenant, r.ID)
	return e
}
