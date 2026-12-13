package metadeploy

import (
	"context"
	"salescompel/internal/mdapi"

	"github.com/jackc/pgx/v5"
)

// Embedded stored children have no catalog rows. Index them alongside stored
// files so records-role discovery can list them without opening a remainder.
func indexChildren(ctx context.Context, tx pgx.Tx, j job, op operation) error {
	for kind, tag := range childTags {
		if kind == "CustomField" || kind == "RecordType" || kind == "ValidationRule" && !op.storedObject && !op.deletion {
			continue
		}
		var names []string
		if !op.deletion && op.c.Node != nil {
			for _, n := range named(op.c.Node, tag) {
				name := op.c.FullName + "." + n.Value("fullName")
				names = append(names, name)
				child := mdapi.Component{Type: kind, FullName: name, FileName: op.c.FileName}
				_, _, err := storeBytes(ctx, tx, j.tenant, j.user, child, n.Marshal())
				if err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and split_part(full_name,'.',1)=$3 and not(full_name=any(coalesce($4::text[],'{}')))", j.tenant, kind, op.c.FullName, names); err != nil {
			return err
		}
	}
	return nil
}
