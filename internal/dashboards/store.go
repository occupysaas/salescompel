package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
	"salescompel/internal/reports"
)

const selection = `id,developer_name,label,description,folder,owner_user_id,components,last_modified_date`

func missing() error { return contract.Problem(404, "NOT_FOUND", "Dashboard not found") }
func denied() error {
	return contract.Problem(403, "INSUFFICIENT_ACCESS", "Insufficient access to dashboard")
}
func scan(row pgx.Row, p policy.Principal) (Dashboard, error) {
	var d Dashboard
	var raw []byte
	e := row.Scan(&d.ID, &d.DeveloperName, &d.Label, &d.Description, &d.Folder, &d.OwnerID, &raw, &d.LastModifiedDate)
	if errors.Is(e, pgx.ErrNoRows) {
		return d, missing()
	}
	if e != nil {
		return d, e
	}
	d.Components, e = decodeStoredComponents(raw)
	d.OwnedByMe = d.OwnerID == p.User
	d.CanEdit = canEdit(p, d)
	return d, e
}

// spec: fld-02, fld-03, dsh-03
func List(ctx context.Context, db pgx.Tx, p policy.Principal, folder, q string) ([]Dashboard, error) {
	if folder == "" {
		folder = "All"
	}
	if folder != "All" && folder != "Private" && folder != "Public" {
		return nil, integrity("folder")
	}
	out := []Dashboard{}
	if !p.Perms.System().RunReports {
		return out, nil
	}
	rows, e := db.Query(ctx, `SELECT `+selection+` FROM sc_ui.dashboards WHERE tenant_id=$1 AND (folder='Public' OR owner_user_id=$2) AND ($3='All' OR folder=$3) AND (strpos(lower(label),lower($4))>0 OR strpos(lower(developer_name),lower($4))>0) ORDER BY label,id`, p.Tenant, p.User, folder, q)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		d, e := scan(rows, p)
		if e != nil {
			return nil, e
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func load(ctx context.Context, db pgx.Tx, p policy.Principal, id string, lock bool) (Dashboard, error) {
	if !p.Perms.System().RunReports {
		return Dashboard{}, missing()
	}
	id, e := recordid.Normalize("01Z", id)
	if e != nil {
		return Dashboard{}, missing()
	}
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	return scan(db.QueryRow(ctx, `SELECT `+selection+` FROM sc_ui.dashboards WHERE tenant_id=$1 AND id=$2 AND (folder='Public' OR owner_user_id=$3)`+suffix, p.Tenant, id, p.User), p)
}

// spec: fld-02
func Get(ctx context.Context, db pgx.Tx, p policy.Principal, snap metadata.Snapshot, id string) (Dashboard, error) {
	return load(ctx, db, p, id, false)
}
func sources(ctx context.Context, db pgx.Tx, p policy.Principal, d *Dashboard) (map[string]reports.Report, error) {
	out := map[string]reports.Report{}
	for i, c := range d.Components {
		id, e := recordid.Normalize("00O", c.ReportID)
		if e != nil {
			return nil, integrity("report")
		}
		d.Components[i].ReportID = id
		if _, ok := out[id]; ok {
			continue
		}
		r, e := reports.LoadForRun(ctx, db, p, id)
		if e != nil {
			return nil, e
		}
		out[id] = r
	}
	return out, nil
}
func storeError(e error) error {
	var pg *pgconn.PgError
	if errors.As(e, &pg) && pg.Code == "23505" {
		return integrity("developer name")
	}
	return e
}

// spec: dsh-01, dsh-02, fld-02, fld-03
func Create(ctx context.Context, db pgx.Tx, p policy.Principal, snap metadata.Snapshot, d Dashboard) (string, error) {
	if d.Folder == "" {
		d.Folder = "Private"
	}
	if !canCreate(p, d.Folder) {
		return "", denied()
	}
	d.Components = append([]Component{}, d.Components...)
	src, e := sources(ctx, db, p, &d)
	if e != nil {
		return "", e
	}
	if e = Validate(d, src); e != nil {
		return "", e
	}
	id, e := recordid.New("01Z")
	if e != nil {
		return "", e
	}
	raw, e := json.Marshal(d.Components)
	if e != nil {
		return "", e
	}
	_, e = db.Exec(ctx, `INSERT INTO sc_ui.dashboards(tenant_id,id,developer_name,label,description,components,folder,owner_user_id,created_by_id,last_modified_by_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8,$8)`, p.Tenant, id, d.DeveloperName, d.Label, d.Description, raw, d.Folder, p.User)
	if e != nil {
		return "", storeError(e)
	}
	return id, indexReports(ctx, db, p.Tenant, id, src)
}
func indexReports(ctx context.Context, db pgx.Tx, tenant, id string, src map[string]reports.Report) error {
	if _, e := db.Exec(ctx, `DELETE FROM sc_ui.dashboard_reports WHERE tenant_id=$1 AND dashboard_id=$2`, tenant, id); e != nil {
		return e
	}
	for rid := range src {
		if _, e := db.Exec(ctx, `INSERT INTO sc_ui.dashboard_reports(tenant_id,dashboard_id,report_id) VALUES($1,$2,$3)`, tenant, id, rid); e != nil {
			return e
		}
	}
	return nil
}

// spec: dsh-01, dsh-02, fld-02
func Update(ctx context.Context, db pgx.Tx, p policy.Principal, snap metadata.Snapshot, id string, d Dashboard) error {
	old, e := load(ctx, db, p, id, true)
	if e != nil {
		return e
	}
	if d.Folder == "" {
		d.Folder = old.Folder
	}
	if !canMove(p, old, d.Folder) {
		return denied()
	}
	d.Components = append([]Component{}, d.Components...)
	src, e := sources(ctx, db, p, &d)
	if e != nil {
		return e
	}
	if e = Validate(d, src); e != nil {
		return e
	}
	raw, e := json.Marshal(d.Components)
	if e != nil {
		return e
	}
	_, e = db.Exec(ctx, `UPDATE sc_ui.dashboards SET developer_name=$3,label=$4,description=$5,folder=$6,components=$7,last_modified_by_id=$8,last_modified_date=now() WHERE tenant_id=$1 AND id=$2`, p.Tenant, old.ID, d.DeveloperName, d.Label, d.Description, d.Folder, raw, p.User)
	if e != nil {
		return storeError(e)
	}
	return indexReports(ctx, db, p.Tenant, old.ID, src)
}

// spec: fld-02, fld-03
func Delete(ctx context.Context, db pgx.Tx, p policy.Principal, id string) error {
	d, e := load(ctx, db, p, id, true)
	if e != nil {
		return e
	}
	if !canEdit(p, d) {
		return denied()
	}
	if _, e = db.Exec(ctx, `DELETE FROM sc_ui.dashboard_reports WHERE tenant_id=$1 AND dashboard_id=$2`, p.Tenant, d.ID); e != nil {
		return e
	}
	_, e = db.Exec(ctx, `DELETE FROM sc_ui.dashboards WHERE tenant_id=$1 AND id=$2`, p.Tenant, d.ID)
	return e
}
