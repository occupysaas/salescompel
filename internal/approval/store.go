package approval

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// Every function runs in the caller's transaction and takes the tenant from
// its salescompel.tenant_id setting, named in each statement as well.
const tenant = `nullif(current_setting('salescompel.tenant_id',true),'')`

// Prefix is the key prefix of ProcessDefinition IDs (seen in the REST
// examples).
const Prefix = "04a"

// ErrNotFound marks a process that isn't stored.
var ErrNotFound = errors.New("no such approval process")

// Def is the stored row of a process.
type Def struct {
	ID, Object, Name, Label, Description, Editability, Shape string
	Active, WasActive                                        bool
	Order                                                    int
}

const defColumns = `id,sobject_type,name,label,description,record_editability,shape,active,was_active,process_order`

func scanDefs(rows pgx.Rows) ([]Def, error) {
	var out []Def
	var d Def
	_, err := pgx.ForEachRow(rows, []any{&d.ID, &d.Object, &d.Name, &d.Label, &d.Description, &d.Editability, &d.Shape, &d.Active, &d.WasActive, &d.Order}, func() error {
		out = append(out, d)
		return nil
	})
	return out, err
}

// Defs lists the stored processes, active first in processOrder, then by
// object and name. object empty means every object.
func Defs(ctx context.Context, db pgx.Tx, object string) ([]Def, error) {
	rows, err := db.Query(ctx, `SELECT `+defColumns+` FROM sc_setup.approval_processes
 WHERE tenant_id=`+tenant+` AND ($1='' OR lower(sobject_type)=lower($1))
 ORDER BY NOT active, lower(sobject_type), process_order, lower(name)`, object)
	if err != nil {
		return nil, err
	}
	return scanDefs(rows)
}

// Get finds the stored row of Object.Name in any case.
func Get(ctx context.Context, db pgx.Tx, object, name string) (Def, error) {
	rows, err := db.Query(ctx, `SELECT `+defColumns+` FROM sc_setup.approval_processes
 WHERE tenant_id=`+tenant+` AND lower(sobject_type)=lower($1) AND lower(name)=lower($2)`, object, name)
	if err != nil {
		return Def{}, err
	}
	defs, err := scanDefs(rows)
	if err != nil {
		return Def{}, err
	}
	if len(defs) == 0 {
		return Def{}, ErrNotFound
	}
	return defs[0], nil
}

// Put stores p's row, keeping the ID of a stored process of the same name in
// any case, and returns the ID. active is what the deploy decided.
func Put(ctx context.Context, tx pgx.Tx, p Process, active bool, by string) (string, error) {
	id, err := recordid.New(Prefix)
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `INSERT INTO sc_setup.approval_processes AS a(tenant_id,id,sobject_type,name,label,description,record_editability,shape,active,was_active,process_order,deployed_by)
 VALUES(`+tenant+`,$1,$2,$3,$4,$5,$6,$7,$8,$8,$9,$10)
 ON CONFLICT(tenant_id,lower(sobject_type),lower(name)) DO UPDATE SET sobject_type=excluded.sobject_type,name=excluded.name,
  label=excluded.label,description=excluded.description,record_editability=excluded.record_editability,shape=excluded.shape,
  active=excluded.active,was_active=a.was_active OR excluded.active,process_order=excluded.process_order,
  deployed_by=excluded.deployed_by,last_modified_date=now()
 RETURNING id`, id, p.Object, p.Name, p.Label, p.Description, p.Editability, p.Shape(), active, p.Order, by).Scan(&id)
	if err != nil {
		return "", err
	}
	return id, bump(ctx, tx)
}

// Delete removes the row of Object.Name.
func Delete(ctx context.Context, tx pgx.Tx, object, name string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM sc_setup.approval_processes WHERE tenant_id=`+tenant+`
 AND lower(sobject_type)=lower($1) AND lower(name)=lower($2)`, object, name); err != nil {
		return err
	}
	return bump(ctx, tx)
}

// DeleteObject removes every process of an object that is deleted.
func DeleteObject(ctx context.Context, tx pgx.Tx, object string) error {
	_, err := tx.Exec(ctx, `DELETE FROM sc_setup.approval_processes WHERE tenant_id=`+tenant+` AND lower(sobject_type)=lower($1)`, object)
	return err
}

func bump(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id="+tenant)
	return err
}

// Load parses the stored processes of object (every object when empty),
// active ones only when active is set, in the order Defs gives. A stored row
// whose file is gone or no longer parses is skipped: deploy refuses both.
func Load(ctx context.Context, db pgx.Tx, object string, active bool) ([]Process, error) {
	defs, err := Defs(ctx, db, object)
	if err != nil {
		return nil, err
	}
	var out []Process
	for _, d := range defs {
		if active && !d.Active {
			continue
		}
		p, err := parseStored(ctx, db, d)
		if err != nil {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// ByID loads one stored process.
func ByID(ctx context.Context, db pgx.Tx, id string) (Process, error) {
	rows, err := db.Query(ctx, `SELECT `+defColumns+` FROM sc_setup.approval_processes WHERE tenant_id=`+tenant+` AND id=$1`, id)
	if err != nil {
		return Process{}, err
	}
	defs, err := scanDefs(rows)
	if err != nil {
		return Process{}, err
	}
	if len(defs) == 0 {
		return Process{}, ErrNotFound
	}
	return parseStored(ctx, db, defs[0])
}

// ByName loads the process named by developer name or ID on object.
func ByName(ctx context.Context, db pgx.Tx, object, nameOrID string) (Process, error) {
	if len(nameOrID) >= 15 && strings.HasPrefix(nameOrID, Prefix) {
		if id, err := recordid.Normalize(Prefix, nameOrID); err == nil {
			p, err := ByID(ctx, db, id)
			if err == nil && !strings.EqualFold(p.Object, object) {
				return Process{}, ErrNotFound
			}
			return p, err
		}
	}
	d, err := Get(ctx, db, object, nameOrID)
	if err != nil {
		return Process{}, err
	}
	return parseStored(ctx, db, d)
}

func parseStored(ctx context.Context, db pgx.Tx, d Def) (Process, error) {
	var content []byte
	err := db.QueryRow(ctx, `SELECT content FROM sc_setup.metadata_components WHERE tenant_id=`+tenant+`
 AND type='ApprovalProcess' AND lower(full_name)=lower($1) ORDER BY full_name LIMIT 1`, d.Object+"."+d.Name).Scan(&content)
	if errors.Is(err, pgx.ErrNoRows) {
		return Process{}, ErrNotFound
	}
	if err != nil {
		return Process{}, err
	}
	p, err := Parse(d.Object+"."+d.Name, content)
	if err != nil {
		return Process{}, err
	}
	p.ID, p.Object, p.Name, p.Active = d.ID, d.Object, d.Name, d.Active
	return p, nil
}
