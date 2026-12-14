package metadeploy

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"strings"
)

const storedText = "Stored by SalesCompel and returned on retrieve; not applied."

func info(c mdapi.Component) []mdapi.DeployMessage {
	m := message(c)
	m.Problem = storedText
	m.ProblemType = "Info"
	return []mdapi.DeployMessage{m}
}

// missingStandard reports a standard object (not __c) SalesCompel lacks. Its
// children and references are kept as text instead of failing.
func missingStandard(s *Snapshot, name string) bool {
	_, err := s.Object(name)
	return err != nil && !strings.HasSuffix(name, "__c")
}

// keep stores the component's text in the remainders without changing the catalog.
func keep(c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	return info(c), &Step{noop}
}
func StoredApplier() applier { return validator(stored) }
func stored(_ context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	raw := s.Files[c.FileName]
	return info(c), &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		return storeBytes(ctx, tx, s.Tenant, s.User, c, raw)
	}}
}
func storeBytes(ctx context.Context, tx pgx.Tx, tenant, user string, c mdapi.Component, raw []byte) (bool, bool, error) {
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	var created bool
	err := tx.QueryRow(ctx, `insert into sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) values($1,$2,$3,$4,$5,$6,$7) on conflict(tenant_id,type,full_name) do update set path=excluded.path,content=excluded.content,sha256=excluded.sha256,modified_by=excluded.modified_by,modified_at=now() where metadata_components.sha256<>excluded.sha256 returning xmax=0`, tenant, c.Type, c.FullName, c.FileName, raw, digest, user).Scan(&created)
	if err == pgx.ErrNoRows {
		return false, false, nil
	}
	return err == nil, created, err
}
