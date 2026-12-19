package metadeploy

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/url"
	"reflect"
	"salescompel/internal/layout"
	"salescompel/internal/mdapi"
	"strings"
)

// layoutFullName encodes the layout part of a full name like a profile name;
// splitLayout reverses it.
func layoutFullName(obj, name string) string {
	return obj + "-" + strings.ReplaceAll(url.QueryEscape(name), "+", " ")
}
func splitLayout(full string) (obj, name string, ok bool) {
	obj, name, ok = strings.Cut(full, "-")
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	return obj, name, ok
}
func named(n *mdapi.Node, key string) []*mdapi.Node {
	var out []*mdapi.Node
	for _, c := range n.Children {
		if c.Name == key {
			out = append(out, c)
		}
	}
	return out
}
func init() { RegisterApplier("Layout", validator(deployLayout)) }
func deployLayout(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	obj, name, ok := splitLayout(c.FullName)
	if !ok || name == "" {
		return failure(c, "layout name required")
	}
	if _, err := s.Object(obj); err != nil {
		if strings.HasSuffix(obj, "__c") {
			return failure(c, missing("object", "CustomObject", obj).Error())
		}
		return stored(ctx, s, c)
	}
	b := layout.Body{Version: 1, Detail: []layout.Section{}, Edit: []layout.Section{}, Related: []layout.RelatedList{}}
	kept := false
	for _, n := range named(c.Node, "layoutSections") {
		cols := named(n, "layoutColumns")
		sec := layout.Section{Heading: n.Value("label"), UseHeading: n.Value("detailHeading") != "false", Columns: max(1, min(len(cols), 2)), Rows: [][]string{}}
		items := make([][]*mdapi.Node, len(cols))
		height := 0
		for i, col := range cols {
			items[i] = named(col, "layoutItems")
			height = max(height, len(items[i]))
		}
		for i := 0; i < height; i++ {
			var row []string
			for _, col := range items {
				if i >= len(col) {
					continue
				}
				field := col[i].Value("field")
				if _, err := s.Field(obj, field); err != nil {
					if strings.HasSuffix(field, "__c") {
						return failure(c, missing("field", "CustomField", obj+"."+field).Error())
					}
					kept = true
					continue
				}
				row = append(row, field)
				if len(row) == sec.Columns {
					sec.Rows = append(sec.Rows, row)
					row = nil
				}
			}
			if len(row) > 0 {
				sec.Rows = append(sec.Rows, row)
			}
		}
		b.Detail = append(b.Detail, sec)
	}
	for _, n := range named(c.Node, "relatedLists") {
		v, keep, err := readRelated(s.Snapshot, obj, n)
		if err != nil {
			return failure(c, err.Error())
		}
		kept = kept || keep
		if v.Relationship != "" {
			b.Related = append(b.Related, v)
		}
	}
	// The assignment rule checkbox (D76-12). Either flag alone counts: an
	// absent one is false, so a default without the show flag is a hidden box
	// that still runs the rule on every save from the app.
	show, def := c.Node.Child("showRunAssignmentRulesCheckbox"), c.Node.Child("runAssignmentRulesDefault")
	if show != nil || def != nil {
		b.AssignmentCheckbox = &layout.AssignmentCheckbox{Show: show != nil && strings.TrimSpace(show.Text) == "true",
			Default: def != nil && strings.TrimSpace(def.Text) == "true"}
	}
	if err := layout.Validate(s.Snapshot, obj, b); err != nil {
		return failure(c, err.Error())
	}
	if s.layouts == nil {
		s.layouts = map[string]bool{}
	}
	s.layouts[c.FullName] = true
	var msgs []mdapi.DeployMessage
	if kept {
		msgs = info(c)
	}
	return msgs, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		var old layout.Body
		err := tx.QueryRow(ctx, "select body from sc_setup.layouts l join sc_catalog.objects o on (o.tenant_id,o.id)=(l.tenant_id,l.object_id) where l.tenant_id=$1 and o.api_name=$2 and l.name=$3", s.Tenant, obj, name).Scan(&old)
		created := errors.Is(err, pgx.ErrNoRows)
		if err != nil && !created {
			return false, false, err
		}
		if !created && reflect.DeepEqual(old, b) {
			return false, false, nil
		}
		_, err = layout.SetBodyTx(ctx, tx, s.Tenant, obj, name, b)
		if err == nil {
			_, err = tx.Exec(ctx, "update sc_setup.revisions set revision=revision+1 where tenant_id=$1", s.Tenant)
		}
		return err == nil, created, err
	}}
}
