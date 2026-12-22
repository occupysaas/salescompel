package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"path"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
)

// Names of email folders and templates are compared ignoring ASCII case, as
// the tables' unique indexes do, while metadata_components keys on the exact
// full name. A redeploy whose name differs only in case therefore renames:
// the new case wins in the table row and in the one stored component, and a
// folder's templates follow their folder (Plan 79, D79-10, D79-19).

// storedFolderType is the type (EmailFolder or EmailTemplateFolder) of the
// folder named name in any case: that of its stored component, counted only
// when a folder row of that name exists. A component left before Plan 79
// without a folder row is no folder (D79-19): "" is returned, and the next
// deploy of the name replaces it (settleEmailFolderCase). Where components of
// both types match one folder row, the one under the row's exact name wins;
// between two of them the type order decides, EmailFolder first, since
// before Plan 79 only an EmailFolder made a folder row. Age never decides.
func storedFolderType(ctx context.Context, tx pgx.Tx, tenant, name string) (string, error) {
	var kind string
	err := tx.QueryRow(ctx, `select c.type from sc_setup.metadata_components c join sc_setup.email_folders f
 on f.tenant_id=$1 and lower(f.developer_name collate "C")=lower(c.full_name collate "C")
 where c.tenant_id=$1 and c.type in ('EmailFolder','EmailTemplateFolder') and lower(c.full_name collate "C")=lower($2::text collate "C")
 order by c.full_name=f.developer_name desc, c.type limit 1`, tenant, name).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return kind, err
}

// settleEmailFolderCase runs after the folder c was stored and its row put
// under c.FullName. It removes every other folder component of the name in
// any case: one of c's type stored under another case, and one of the other
// type, which validate let through only as a component left without a folder
// row before Plan 79 or as the loser of storedFolderType's choice (D79-19).
// It then gives the folder's templates the folder's new case: their
// folder_name, and their components' full name and path. changed reports
// whether any row changed.
func settleEmailFolderCase(ctx context.Context, tx pgx.Tx, tenant, user string, c mdapi.Component) (changed bool, err error) {
	tag, err := tx.Exec(ctx, `delete from sc_setup.metadata_components where tenant_id=$1 and type in ('EmailFolder','EmailTemplateFolder')
 and lower(full_name collate "C")=lower($3::text collate "C") and (type<>$2 or full_name<>$3)`, tenant, c.Type, c.FullName)
	if err != nil {
		return false, err
	}
	changed = tag.RowsAffected() > 0
	id, folder, found, err := lookupEmailFolder(ctx, tx, tenant, c.FullName)
	if err != nil {
		return changed, err
	}
	if !found {
		return changed, fmt.Errorf("email folder %s is missing", c.FullName)
	}
	// Components a deploy before Plan 79 left beside a template under
	// another case of its name (D79-19) would take the same full name once
	// renamed, and metadata_components keys on the exact full name. One
	// component stays per template, as storeEmailTemplate keeps one: the one
	// under the template's own name, else the one under its new name, else
	// the first in byte order.
	tag, err = tx.Exec(ctx, `delete from sc_setup.metadata_components d using sc_setup.email_templates t
 where d.tenant_id=$1 and d.type='EmailTemplate' and t.tenant_id=$1 and t.email_folder_id=$2
 and lower(d.full_name collate "C")=lower((t.folder_name||'/'||t.developer_name) collate "C")
 and d.full_name<>(select k.full_name from sc_setup.metadata_components k where k.tenant_id=$1 and k.type='EmailTemplate'
 and lower(k.full_name collate "C")=lower((t.folder_name||'/'||t.developer_name) collate "C")
 order by k.full_name=(t.folder_name||'/'||t.developer_name) desc, k.full_name=($3::text||'/'||t.developer_name) desc, k.full_name collate "C" limit 1)`, tenant, id, folder)
	if err != nil {
		return changed, err
	}
	changed = changed || tag.RowsAffected() > 0
	rows, err := tx.Query(ctx, `select c.full_name,c.path,t.developer_name from sc_setup.metadata_components c join `+emailTemplateJoin+`
 where c.tenant_id=$1 and c.type='EmailTemplate' and t.email_folder_id=$2 and c.full_name<>$3::text||'/'||t.developer_name`, tenant, id, folder)
	if err != nil {
		return changed, err
	}
	stale, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([3]string, error) {
		var v [3]string
		err := row.Scan(&v[0], &v[1], &v[2])
		return v, err
	})
	if err != nil {
		return changed, err
	}
	for _, v := range stale {
		full := folder + "/" + v[2]
		_, err := tx.Exec(ctx, `update sc_setup.metadata_components set full_name=$3,path=$4,modified_by=$5,modified_at=now() where tenant_id=$1 and type='EmailTemplate' and full_name=$2`,
			tenant, v[0], full, "email/"+full+path.Ext(v[1]), user)
		if err != nil {
			return changed, err
		}
		changed = true
	}
	tag, err = tx.Exec(ctx, `update sc_setup.email_templates set folder_name=$3,modified_by=$4,modified_at=now() where tenant_id=$1 and email_folder_id=$2 and folder_name<>$3`, tenant, id, folder, user)
	if err != nil {
		return changed, err
	}
	return changed || tag.RowsAffected() > 0, nil
}

// storeEmailTemplate stores a template's -meta.xml bytes once its row is put
// under name: under the full name the row now has (the folder row's case and
// the template's deployed case) and the content file's path in that case.
// Any other component of the template, stored under another case by an
// earlier deploy or left before Plan 79 (D79-19), is removed, so one stored
// component remains.
func storeEmailTemplate(ctx context.Context, tx pgx.Tx, tenant, user string, c mdapi.Component, raw []byte, name string) (bool, error) {
	var folder, developer string
	err := tx.QueryRow(ctx, `select folder_name,developer_name from sc_setup.email_templates where tenant_id=$1 and lower(developer_name collate "C")=lower($2::text collate "C")`, tenant, name).Scan(&folder, &developer)
	if err != nil {
		return false, err
	}
	c.FullName = folder + "/" + developer
	c.FileName = "email/" + c.FullName + path.Ext(c.FileName)
	stored, _, err := storeBytes(ctx, tx, tenant, user, c, raw)
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `delete from sc_setup.metadata_components where tenant_id=$1 and type='EmailTemplate'
 and lower(full_name collate "C")=lower($2::text collate "C") and full_name<>$2`, tenant, c.FullName)
	return stored || tag.RowsAffected() > 0, err
}
