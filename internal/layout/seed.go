package layout

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// SeedDefaults follows metadata.SeedTenant in the provisioning transaction.
// Existing layouts, including administrator edits, are preserved.
func SeedDefaults(ctx context.Context, tx pgx.Tx, tenant string) error {
	for _, object := range []string{"Account", "Contact", "Opportunity", "Product2", "Pricebook2"} {
		id, e := recordid.New("00h")
		if e != nil {
			return e
		}
		raw, e := json.Marshal(DefaultBody(object))
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO sc_setup.layouts(tenant_id,id,object_id,name,body)
 SELECT $1,$2,id,$3,$4 FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name=$5
 ON CONFLICT(tenant_id,object_id,name) DO NOTHING`, tenant, id, object+" Layout", raw, object)
		if e != nil {
			return e
		}
	}
	return nil
}
