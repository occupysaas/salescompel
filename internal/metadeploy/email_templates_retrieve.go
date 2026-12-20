package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
)

// Retrieve, list and destructive changes of email templates and folders
// (Plan 79, D79-10, D79-19). A template is listed and retrieved only when it
// has a template row: a metadata_components row of type EmailTemplate without
// one was left by a deploy before Plan 79 and is skipped.

const destructivePreFile = "destructiveChangesPre.xml"

// emailTemplateJoin joins a stored EmailTemplate component c to its template
// row t, comparing names as the tables' unique indexes do.
const emailTemplateJoin = `sc_setup.email_templates t on t.tenant_id=c.tenant_id and lower((t.folder_name||'/'||t.developer_name) collate "C")=lower(c.full_name collate "C")`

// emailListQuery is ListMetadata's property query ($1 tenant, $2 type) for
// EmailTemplate and both folder types; ok is false for every other type.
func emailListQuery(kind string) (query string, ok bool) {
	switch kind {
	case "EmailTemplate":
		// The component row holds only the -meta.xml bytes, so a change to
		// the content file alone moves only the template row: the later of
		// the two is the template's date and user.
		return `select c.full_name,c.path,case when t.modified_at>c.modified_at then t.modified_by else c.modified_by end,greatest(c.modified_at,t.modified_at)
 from sc_setup.metadata_components c join ` + emailTemplateJoin + `
 where c.tenant_id=$1 and c.type=$2`, true
	case "EmailFolder", "EmailTemplateFolder":
		return `select c.full_name,c.path,c.modified_by,c.modified_at from sc_setup.metadata_components c where c.tenant_id=$1 and c.type=$2
 and exists(select from sc_setup.email_folders f where f.tenant_id=c.tenant_id and lower(f.developer_name collate "C")=lower(c.full_name collate "C"))`, true
	}
	return "", false
}

// withEmailFolders adds the stored folders to the members of EmailTemplate:
// a package.xml lists a folder beside its templates (D79-10). Other types are
// returned as they are.
func withEmailFolders(ctx context.Context, q Querier, tenant, kind string, props []mdapi.FileProperties) ([]mdapi.FileProperties, error) {
	if kind != "EmailTemplate" {
		return props, nil
	}
	folders, err := ListMetadata(ctx, q, tenant, []mdapi.ListQuery{{Type: "EmailFolder"}, {Type: "EmailTemplateFolder"}})
	return append(props, folders...), err
}

// emailTemplateFiles returns a template's content file and -meta.xml file as
// they were deployed.
func emailTemplateFiles(ctx context.Context, tx pgx.Tx, tenant, fullName string) (content, meta []byte, err error) {
	err = tx.QueryRow(ctx, `select t.content,c.content from sc_setup.metadata_components c join `+emailTemplateJoin+`
 where c.tenant_id=$1 and c.type='EmailTemplate' and c.full_name=$2`, tenant, fullName).Scan(&content, &meta)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, fmt.Errorf("missing stored component %s", fullName)
	}
	return content, meta, err
}

// emailContent is generate's result for a template: its content file.
func emailContent(ctx context.Context, tx pgx.Tx, tenant string, p mdapi.FileProperties) ([]byte, error) {
	content, _, err := emailTemplateFiles(ctx, tx, tenant, p.FullName)
	return content, err
}

// emailMetaFile adds a template's -meta.xml file beside its content file
// (p.FileName); it does nothing for other types.
func emailMetaFile(ctx context.Context, tx pgx.Tx, tenant string, p mdapi.FileProperties, files map[string][]byte) error {
	if p.Type != "EmailTemplate" {
		return nil
	}
	_, meta, err := emailTemplateFiles(ctx, tx, tenant, p.FullName)
	if err == nil {
		files[p.FileName+"-meta.xml"] = meta
	}
	return err
}

// destructiveEmail deletes an email template (F/T) or folder (F, under
// EmailTemplate, EmailFolder or EmailTemplateFolder). handled is false when
// no template or folder row has the name, or when the folder is stored under
// the other folder type than the one named, so the caller falls back to the
// stored component path (which also removes a row left before Plan 79,
// D79-19) and its "No T named" warning.
func destructiveEmail(ctx context.Context, s *Snapshot, c mdapi.Component) (msgs []mdapi.DeployMessage, step *Step, handled bool) {
	if c.Type != "EmailTemplate" || !strings.Contains(c.FullName, "/") {
		return destructiveEmailFolder(ctx, s, c)
	}
	var id string
	err := s.Tx.QueryRow(ctx, `select id from sc_setup.email_templates where tenant_id=$1 and lower((folder_name||'/'||developer_name) collate "C")=lower($2::text collate "C")`, s.Tenant, c.FullName).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, false
	}
	if err != nil {
		return failIf(c, err)
	}
	if c.FileName == destructivePreFile {
		s.preDeleted("", []string{c.FullName})
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		err := removeEmailTemplate(ctx, tx, s.Tenant, id)
		if err == nil {
			err = bumpSetupRevision(ctx, tx, s.Tenant)
		}
		return err == nil, false, err
	}}, true
}

// destructiveEmailFolder deletes a folder whose templates this deploy deletes
// too; any other template keeps it, and it is refused (D79-10). Its step
// removes those templates first, so the templates go before the folder
// whatever order the destructive lists name them in.
func destructiveEmailFolder(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step, bool) {
	id, name, found, err := lookupEmailFolder(ctx, s.Tx, s.Tenant, c.FullName)
	if err != nil || !found {
		return failIf(c, err)
	}
	if c.Type != "EmailTemplate" {
		// A folder type names only a folder stored under that type.
		kind, err := storedFolderType(ctx, s.Tx, s.Tenant, name)
		if err != nil || (kind != "" && kind != c.Type) {
			return failIf(c, err)
		}
	}
	named, err := destructiveTemplateNames(s, c.FileName)
	if err != nil {
		return failIf(c, err)
	}
	rows, err := s.Tx.Query(ctx, "select id,folder_name||'/'||developer_name from sc_setup.email_templates where tenant_id=$1 and email_folder_id=$2", s.Tenant, id)
	if err != nil {
		return failIf(c, err)
	}
	held, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var v [2]string
		err := row.Scan(&v[0], &v[1])
		return v, err
	})
	if err != nil {
		return failIf(c, err)
	}
	inUse := false
	var remove []string
	for _, h := range held {
		if !named[asciiLower(h[1])] {
			inUse = true
		}
		remove = append(remove, h[0])
	}
	// A template this deploy puts in the folder keeps it in use as well.
	for template, folder := range s.emailState().templates {
		if folder == asciiLower(name) && !named[folder+"/"+template] {
			inUse = true
		}
	}
	if inUse {
		m, _ := failure(c, fmt.Sprintf("Folder %s is not empty.", c.FullName))
		return m, nil, true
	}
	if c.FileName == destructivePreFile {
		names := make([]string, len(held))
		for i, h := range held {
			names[i] = h[1]
		}
		s.preDeleted(name, names)
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		err := removeEmailFolder(ctx, tx, s.Tenant, id, remove)
		return err == nil, false, err
	}}, true
}

// destructiveTemplateNames are the EmailTemplate members (asciiLower) that
// this deploy deletes no later than the destructive list file: those of file
// itself and those of the pre-deploy list.
func destructiveTemplateNames(s *Snapshot, file string) (map[string]bool, error) {
	names := map[string]bool{}
	for _, f := range []string{file, destructivePreFile} {
		raw, ok := s.Files[f]
		if !ok {
			continue
		}
		p, err := mdapi.ParsePackage(raw)
		if err != nil {
			return nil, err
		}
		for _, t := range p.Types {
			if t.Name != "EmailTemplate" {
				continue
			}
			for _, m := range t.Members {
				names[asciiLower(m)] = true
			}
		}
	}
	return names, nil
}

// removeEmailTemplate deletes a template row and its stored -meta.xml bytes.
// A template already removed (by its folder's step) is no error.
func removeEmailTemplate(ctx context.Context, tx pgx.Tx, tenant, id string) error {
	_, err := tx.Exec(ctx, `delete from sc_setup.metadata_components c using sc_setup.email_templates t
 where t.tenant_id=$1 and t.id=$2 and c.tenant_id=$1 and c.type='EmailTemplate' and lower(c.full_name collate "C")=lower((t.folder_name||'/'||t.developer_name) collate "C")`, tenant, id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "delete from sc_setup.email_templates where tenant_id=$1 and id=$2", tenant, id)
	return err
}

// removeEmailFolder deletes the folder's templates that the deploy deletes,
// then the folder row and its stored bytes. A template still in the folder
// fails the delete on the folder key, so the deploy fails closed.
func removeEmailFolder(ctx context.Context, tx pgx.Tx, tenant, id string, templates []string) error {
	for _, t := range templates {
		if err := removeEmailTemplate(ctx, tx, tenant, t); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `delete from sc_setup.metadata_components c using sc_setup.email_folders f
 where f.tenant_id=$1 and f.id=$2 and c.tenant_id=$1 and c.type in ('EmailFolder','EmailTemplateFolder') and lower(c.full_name collate "C")=lower(f.developer_name collate "C")`, tenant, id)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "delete from sc_setup.email_folders where tenant_id=$1 and id=$2", tenant, id); err != nil {
		return err
	}
	return bumpSetupRevision(ctx, tx, tenant)
}
