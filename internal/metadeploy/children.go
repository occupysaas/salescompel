package metadeploy

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/jackc/pgx/v5"
)

// Embedded stored children have no catalog rows. Index them alongside stored
// files so records-role discovery can list them without opening a remainder.
func indexChildren(ctx context.Context, tx pgx.Tx, j job, op operation) error {
	for kind, tag := range childTags {
		if kind == "CustomField" || kind == "RecordType" || kind == "ValidationRule" {
			continue
		}
		var names []string
		if !op.deletion && op.c.Node != nil {
			for _, n := range named(op.c.Node, tag) {
				name := op.c.FullName + "." + n.Value("fullName")
				names = append(names, name)
				content := n.Marshal()
				_, err := tx.Exec(ctx, `insert into sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) values($1,$2,$3,$4,$5,$6,$7) on conflict(tenant_id,type,full_name) do update set content=excluded.content,sha256=excluded.sha256,modified_by=excluded.modified_by,modified_at=now() where metadata_components.sha256<>excluded.sha256`, j.tenant, kind, name, op.c.FileName, content, fmt.Sprintf("%x", sha256.Sum256(content)), j.user)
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
