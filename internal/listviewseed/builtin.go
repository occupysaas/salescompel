// Package listviewseed is the metadata-independent storage core used during
// catalog creation and by listviews. It never changes existing built-ins.
package listviewseed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"salescompel/internal/recordid"
	"salescompel/internal/searchindex"
)

func Ensure(ctx context.Context, db searchindex.DB, tenant, objectID, object, plural string, owner bool, columns []string) error {
	for _, builtin := range []string{"All", "Mine", "Recent"} {
		if builtin == "Mine" && !owner {
			continue
		}
		prefix, label, scope := builtin, builtin, "Everything"
		filters := `[]`
		if object == "Lead" && builtin == "All" {
			prefix, label = "AllOpen", "All Open"
			filters = `[{"field":"IsConverted","operation":"equals","value":"false"}]`
		}
		if builtin == "Mine" {
			prefix, label, scope = "My", "My", "Mine"
		}
		if object == "Task" && builtin == "Mine" {
			prefix, label = "MyOpen", "My Open"
			filters = `[{"field":"IsClosed","operation":"equals","value":"false"}]`
		}
		if object == "Campaign" && builtin == "Mine" {
			prefix, label = "MyActive", "My Active"
			filters = `[{"field":"IsActive","operation":"equals","value":"true"}]`
		}
		if builtin == "Recent" {
			prefix, label = "RecentlyViewed", "Recently Viewed"
		}
		sum := sha256.Sum256([]byte(tenant + "\x00" + object + "\x00" + builtin))
		base := "00B" + hex.EncodeToString(sum[:6])
		id := base + recordid.Checksum(base)
		raw, e := json.Marshal(columns)
		if e != nil {
			return e
		}
		_, e = db.Exec(ctx, `INSERT INTO sc_ui.list_views(tenant_id,id,object_id,developer_name,label,visibility,builtin,filter_scope,filters,columns,sort_field,sort_direction) VALUES($1,$2,$3,$4,$5,'Everyone',$6,$7,$10,$8,$9,'ASC') ON CONFLICT(tenant_id,id) DO NOTHING`, tenant, id, objectID, prefix+strings.ReplaceAll(plural, " ", ""), label+" "+plural, builtin, scope, raw, columns[0], filters)
		if e != nil {
			return e
		}
	}
	return nil
}
