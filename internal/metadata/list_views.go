package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/listviewseed"
)

// repairListViews uses the default layout's first section, mirroring
// layout.ListColumns without importing layout (which depends on metadata).
func repairListViews(ctx context.Context, tx pgx.Tx, tenant string, o Object, deleted string) error {
	var raw []byte
	e := tx.QueryRow(ctx, `SELECT body FROM sc_setup.layouts WHERE tenant_id=$1 AND object_id=$2 AND name=$3 LIMIT 1`, tenant, o.ID, o.Label+" Layout").Scan(&raw)
	var body struct {
		Detail []struct {
			Rows [][]string `json:"rows"`
		} `json:"detailSections"`
	}
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	rows := [][]string{}
	if e == nil {
		if e = json.Unmarshal(raw, &body); e != nil {
			return e
		}
		if len(body.Detail) > 0 {
			rows = body.Detail[0].Rows
		}
	} else {
		for _, f := range o.Fields {
			rows = append(rows, []string{f.Name})
		}
	}
	defaults := []string{}
	seen := map[string]bool{}
	limit := 4
	for _, f := range o.Fields {
		if f.NameField && f.Name != deleted {
			defaults = append(defaults, f.Name)
			seen[f.Name] = true
			limit = 5
			break
		}
	}
	for _, row := range rows {
		for _, name := range row {
			for _, f := range o.Fields {
				if len(defaults) >= limit || f.Name != name || f.Name == deleted || seen[f.Name] || f.Type == "textarea" || f.Type == "address" || f.Type == "location" || f.CompoundFieldName != nil || f.Type == "reference" && f.RelationshipName == nil {
					continue
				}
				defaults = append(defaults, f.Name)
				seen[f.Name] = true
			}
		}
	}
	if len(defaults) == 0 {
		defaults = []string{"Id"}
	}
	sort := "Id"
	for _, name := range defaults {
		for _, f := range o.Fields {
			if f.Name == name && f.Sortable {
				sort = name
				break
			}
		}
		if sort != "Id" {
			break
		}
	}
	return listviewseed.RemoveField(ctx, tx, tenant, o.ID, deleted, defaults, sort)
}
