package listviewseed

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/searchindex"
	"strings"
)

// RemoveField repairs persisted views inside the catalog deletion transaction.
// Defaults are resolved against the remaining fields and the default layout.
func RemoveField(ctx context.Context, db searchindex.DB, tenant, objectID, field string, defaults []string, defaultSort string) error {
	rows, e := db.Query(ctx, `SELECT id,columns,filters,sort_field FROM sc_ui.list_views WHERE tenant_id=$1 AND object_id=$2 FOR UPDATE`, tenant, objectID)
	if e != nil {
		return e
	}
	type stored struct {
		id, sort         string
		columns, filters []byte
	}
	views, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (stored, error) {
		v := stored{}
		e := row.Scan(&v.id, &v.columns, &v.filters, &v.sort)
		return v, e
	})
	if e != nil {
		return e
	}
	for _, view := range views {
		var columns []string
		var filters []json.RawMessage
		if e = json.Unmarshal(view.columns, &columns); e != nil {
			return e
		}
		if e = json.Unmarshal(view.filters, &filters); e != nil {
			return e
		}
		keptColumns := []string{}
		keptFilters := []json.RawMessage{}
		changed := false
		for _, name := range columns {
			if strings.EqualFold(name, field) {
				changed = true
			} else {
				keptColumns = append(keptColumns, name)
			}
		}
		for _, filter := range filters {
			var head struct{ Field string }
			if e = json.Unmarshal(filter, &head); e != nil {
				return e
			}
			if strings.EqualFold(head.Field, field) {
				changed = true
			} else {
				keptFilters = append(keptFilters, filter)
			}
		}
		if strings.EqualFold(view.sort, field) {
			view.sort = defaultSort
			changed = true
		}
		if !changed {
			continue
		}
		if len(keptColumns) == 0 {
			keptColumns = defaults
		}
		cols, _ := json.Marshal(keptColumns)
		raw, _ := json.Marshal(keptFilters)
		_, e = db.Exec(ctx, `UPDATE sc_ui.list_views SET columns=$3,filters=$4,sort_field=$5,last_modified_date=now() WHERE tenant_id=$1 AND id=$2`, tenant, view.id, cols, raw, view.sort)
		if e != nil {
			return e
		}
	}
	return nil
}
