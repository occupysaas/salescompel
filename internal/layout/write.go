package layout

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

func SetBodyTx(ctx context.Context, tx pgx.Tx, tenant, object, name string, b Body) (string, error) {
	id, err := recordid.New("00h")
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `insert into sc_setup.layouts(tenant_id,id,object_id,name,body) select $1,$2,id,$4,$5 from sc_catalog.objects where tenant_id=$1 and api_name=$3 on conflict(tenant_id,object_id,name) do update set body=excluded.body returning id`, tenant, id, object, name, b).Scan(&id)
	return id, err
}
func AssignTx(ctx context.Context, tx pgx.Tx, tenant, object, profileID, name string) error {
	var id, oid string
	err := tx.QueryRow(ctx, `select l.id,l.object_id from sc_setup.layouts l join sc_catalog.objects o on (o.tenant_id,o.id)=(l.tenant_id,l.object_id) where l.tenant_id=$1 and o.api_name=$2 and l.name=$3 for update of l`, tenant, object, name).Scan(&id, &oid)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("unknown layout %q", name)
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into sc_setup.layout_assignments(tenant_id,profile_id,object_id,layout_id) values($1,$2,$3,$4) on conflict(tenant_id,profile_id,object_id) do update set layout_id=excluded.layout_id`, tenant, profileID, oid, id)
	return err
}
