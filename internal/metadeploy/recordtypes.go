package metadeploy

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

func recordType(_ context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	if missingStandard(s, c.Parent) {
		return keep(c)
	}
	if _, err := s.Object(c.Parent); err != nil {
		return failure(c, "In field: object - no CustomObject named "+c.Parent+" found")
	}
	id, exists := s.RecordTypes[c.FullName]
	if !exists {
		var err error
		id, err = recordid.New("012")
		if err != nil {
			return failure(c, err.Error())
		}
	}
	n := c.Node
	if n.Value("label") == "" || n.Value("fullName") == "" {
		return failure(c, "invalid record type name or label")
	}
	s.RecordTypes[c.FullName] = id
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		if _, err := metadata.AddRecordTypeFieldTx(ctx, tx, s.Tenant, c.Parent); err != nil {
			return false, false, err
		}
		tag, err := tx.Exec(ctx, `insert into sc_setup.record_types(id,tenant_id,sobject_type,developer_name,name,description,is_active,business_process,created_by,modified_by) values($1,$2,$3,$4,$5,$6,$7,$8,$9,$9) on conflict(tenant_id,sobject_type,developer_name) do update set name=excluded.name,description=excluded.description,is_active=excluded.is_active,business_process=excluded.business_process,modified_by=excluded.modified_by,modified_at=now() where (record_types.name,record_types.description,record_types.is_active,record_types.business_process) is distinct from (excluded.name,excluded.description,excluded.is_active,excluded.business_process)`, id, s.Tenant, c.Parent, n.Value("fullName"), n.Value("label"), n.Value("description"), n.Value("active") != "false", n.Value("businessProcess"), s.User)
		return tag.RowsAffected() > 0, !exists && err == nil, err
	}}
}
