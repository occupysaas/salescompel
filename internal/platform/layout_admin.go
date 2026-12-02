package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// LayoutInfo describes a stored layout and the profile names assigned to it.
type LayoutInfo struct {
	ID, Object, Name string
	Profiles         []string
}

// Layouts lists stored layouts by object and name, optionally for one object.
func (s *Store) Layouts(ctx context.Context, tenant, object string) ([]LayoutInfo, error) {
	out := []LayoutInfo{}
	e := s.tenantTx(ctx, tenant, func(tx pgx.Tx, snap metadata.Snapshot) error {
		objectID := ""
		if object != "" {
			o, e := recordObject(snap, object)
			if e != nil {
				return e
			}
			objectID = o.ID
		}
		rows, e := tx.Query(ctx, `SELECT l.id,o.api_name,l.name,
   ARRAY(SELECT p.name FROM sc_setup.layout_assignments a JOIN sc_setup.profiles p ON p.tenant_id=a.tenant_id AND p.id=a.profile_id
    WHERE a.tenant_id=l.tenant_id AND a.object_id=l.object_id AND a.layout_id=l.id ORDER BY p.name)
   FROM sc_setup.layouts l JOIN sc_catalog.objects o ON o.tenant_id=l.tenant_id AND o.id=l.object_id
   WHERE l.tenant_id=$1 AND ($2='' OR l.object_id=$2) ORDER BY o.api_name,l.name`, tenant, objectID)
		if e != nil {
			return e
		}
		out, e = pgx.CollectRows(rows, func(row pgx.CollectableRow) (LayoutInfo, error) {
			var v LayoutInfo
			e := row.Scan(&v.ID, &v.Object, &v.Name, &v.Profiles)
			return v, e
		})
		return e
	})
	return out, e
}

func layoutName(name string) error {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 255 {
		return errors.New("layout name required (at most 255 characters)")
	}
	return nil
}

func layoutID(ctx context.Context, tx pgx.Tx, tenant, objectID, name string) (string, error) {
	var id string
	// Serialize assignment and deletion so an assigned layout always yields a
	// useful profile-name error rather than a foreign-key error.
	e := tx.QueryRow(ctx, `SELECT id FROM sc_setup.layouts WHERE tenant_id=$1 AND object_id=$2 AND name=$3 FOR UPDATE`, tenant, objectID, name).Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", fmt.Errorf("unknown layout %q", name)
	}
	return id, e
}

func bumpLayoutRevision(ctx context.Context, tx pgx.Tx, tenant string) error {
	_, e := tx.Exec(ctx, `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, tenant)
	return e
}

// SetLayout validates and creates or replaces a layout, preserving its ID.
func (s *Store) SetLayout(ctx context.Context, tenant, object, name string, raw []byte) (string, error) {
	var id string
	e := s.tenantTx(ctx, tenant, func(tx pgx.Tx, snap metadata.Snapshot) error {
		if e := layoutName(name); e != nil {
			return e
		}
		var body layout.Body
		if e := json.Unmarshal(raw, &body); e != nil {
			return contract.Invalid("INVALID_LAYOUT", "Invalid layout JSON: "+e.Error())
		}
		if e := layout.Validate(snap, object, body); e != nil {
			return e
		}
		o, e := recordObject(snap, object)
		if e != nil {
			return e
		}
		raw, e = json.Marshal(body)
		if e != nil {
			return e
		}
		newID, e := recordid.New("00h")
		if e != nil {
			return e
		}
		if e = tx.QueryRow(ctx, `INSERT INTO sc_setup.layouts(tenant_id,id,object_id,name,body) VALUES($1,$2,$3,$4,$5)
   ON CONFLICT(tenant_id,object_id,name) DO UPDATE SET body=excluded.body RETURNING id`, tenant, newID, o.ID, name, raw).Scan(&id); e != nil {
			return e
		}
		return bumpLayoutRevision(ctx, tx, tenant)
	})
	return id, e
}

// ShowLayout returns the versioned Body with stable indentation and a newline.
func (s *Store) ShowLayout(ctx context.Context, tenant, object, name string) ([]byte, error) {
	var out []byte
	e := s.tenantTx(ctx, tenant, func(tx pgx.Tx, snap metadata.Snapshot) error {
		o, e := recordObject(snap, object)
		if e != nil {
			return e
		}
		var raw []byte
		e = tx.QueryRow(ctx, `SELECT body FROM sc_setup.layouts WHERE tenant_id=$1 AND object_id=$2 AND name=$3`, tenant, o.ID, name).Scan(&raw)
		if errors.Is(e, pgx.ErrNoRows) {
			return fmt.Errorf("unknown layout %q", name)
		}
		if e != nil {
			return e
		}
		var body layout.Body
		if e = json.Unmarshal(raw, &body); e != nil {
			return e
		}
		out, e = json.MarshalIndent(body, "", "  ")
		if e == nil {
			out = append(out, '\n')
		}
		return e
	})
	return out, e
}

// AssignLayout resolves a tenant's profile by Name and replaces its assignment.
func (s *Store) AssignLayout(ctx context.Context, tenant, object, profile, name string) error {
	return s.tenantTx(ctx, tenant, func(tx pgx.Tx, snap metadata.Snapshot) error {
		o, e := recordObject(snap, object)
		if e != nil {
			return e
		}
		var profileID string
		e = tx.QueryRow(ctx, `SELECT id FROM sc_setup.profiles WHERE tenant_id=$1 AND name=$2`, tenant, profile).Scan(&profileID)
		if errors.Is(e, pgx.ErrNoRows) {
			return fmt.Errorf("unknown profile %q", profile)
		}
		if e != nil {
			return e
		}
		id, e := layoutID(ctx, tx, tenant, o.ID, name)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO sc_setup.layout_assignments(tenant_id,profile_id,object_id,layout_id) VALUES($1,$2,$3,$4)
   ON CONFLICT(tenant_id,profile_id,object_id) DO UPDATE SET layout_id=excluded.layout_id`, tenant, profileID, o.ID, id)
		if e != nil {
			return e
		}
		return bumpLayoutRevision(ctx, tx, tenant)
	})
}

// DeleteLayout refuses assigned layouts and names the assigning profiles.
func (s *Store) DeleteLayout(ctx context.Context, tenant, object, name string) error {
	return s.tenantTx(ctx, tenant, func(tx pgx.Tx, snap metadata.Snapshot) error {
		o, e := recordObject(snap, object)
		if e != nil {
			return e
		}
		id, e := layoutID(ctx, tx, tenant, o.ID, name)
		if e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT p.name FROM sc_setup.layout_assignments a JOIN sc_setup.profiles p ON p.tenant_id=a.tenant_id AND p.id=a.profile_id
   WHERE a.tenant_id=$1 AND a.object_id=$2 AND a.layout_id=$3 ORDER BY p.name`, tenant, o.ID, id)
		if e != nil {
			return e
		}
		profiles, e := pgx.CollectRows(rows, pgx.RowTo[string])
		if e != nil {
			return e
		}
		if len(profiles) > 0 {
			return fmt.Errorf("layout is assigned to: %s", strings.Join(profiles, ", "))
		}
		if _, e = tx.Exec(ctx, `DELETE FROM sc_setup.layouts WHERE tenant_id=$1 AND id=$2`, tenant, id); e != nil {
			return e
		}
		return bumpLayoutRevision(ctx, tx, tenant)
	})
}
