package metadeploy

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/layout"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"slices"
	"strings"
)

func generateLayout(ctx context.Context, tx pgx.Tx, s metadata.Snapshot, full string, r *mdapi.Node) (*mdapi.Node, error) {
	obj, name, _ := strings.Cut(full, "-")
	var b layout.Body
	err := tx.QueryRow(ctx, "select body from sc_setup.layouts l join sc_catalog.objects o on (o.tenant_id,o.id)=(l.tenant_id,l.object_id) where l.tenant_id=$1 and o.api_name=$2 and l.name=$3", s.Tenant, obj, name).Scan(&b)
	if err != nil {
		return nil, err
	}
	if r == nil {
		r = node("Layout")
	}
	previous := named(r, "layoutSections")
	r.Children = slices.DeleteFunc(r.Children, func(n *mdapi.Node) bool { return n.Name == "layoutSections" })
	for _, sec := range b.Detail {
		n := node("layoutSections", "label", sec.Heading)
		for i, old := range previous {
			if old != nil && old.Value("label") == sec.Heading {
				n = old
				previous[i] = nil
				break
			}
		}
		mergeColumns(s, obj, n, sec)
		r.Children = append(r.Children, n)
	}
	writeRelated(s, obj, r, b.Related)
	return r, nil
}

// Keep all original cells when the translated rows agree. After an external
// edit, reuse items by field identity and preserve the unmodelled cells.
func mergeColumns(s metadata.Snapshot, obj string, n *mdapi.Node, sec layout.Section) {
	cols := named(n, "layoutColumns")
	for len(cols) < sec.Columns {
		col := node("layoutColumns")
		n.Children = append(n.Children, col)
		cols = append(cols, col)
	}
	old := map[string]*mdapi.Node{}
	items := make([][]*mdapi.Node, len(cols))
	height := 0
	for i, col := range cols {
		items[i] = named(col, "layoutItems")
		height = max(height, len(items[i]))
	}
	var rows [][]string
	for row := 0; row < height; row++ {
		var names []string
		for _, col := range items {
			if row >= len(col) {
				continue
			}
			item := col[row]
			f := item.Value("field")
			if _, err := s.Field(obj, f); err == nil {
				old[f] = item
				names = append(names, f)
				if len(names) == sec.Columns {
					rows = append(rows, names)
					names = nil
				}
			}
		}
		if len(names) > 0 {
			rows = append(rows, names)
		}
	}
	if slices.EqualFunc(rows, sec.Rows, slices.Equal[[]string]) {
		return
	}
	for i, col := range cols {
		var placed []*mdapi.Node
		for _, row := range sec.Rows {
			if i >= len(row) {
				continue
			}
			f := row[i]
			item := old[f]
			if item == nil {
				item = node("layoutItems", "field", f, "behavior", "Edit")
			}
			placed = append(placed, item)
		}
		for pos, item := range items[i] {
			if _, err := s.Field(obj, item.Value("field")); err != nil {
				placed = slices.Insert(placed, min(pos, len(placed)), item)
			}
		}
		col.Children = slices.DeleteFunc(col.Children, func(c *mdapi.Node) bool { return c.Name == "layoutItems" })
		col.Children = append(col.Children, placed...)
	}
}
