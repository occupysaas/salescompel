package metadeploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/emailtemplate"
	"salescompel/internal/mdapi"
	"salescompel/internal/recordid"
)

// Email templates and their folders (Plan 79, D79-05, D79-07, D79-09, D79-10).
// The -meta.xml bytes go to sc_setup.metadata_components, as every stored
// type's do; the usable form goes to sc_setup.email_folders and
// sc_setup.email_templates. Both are written only in the apply's
// metadata.OwnerTx, and each change bumps sc_setup.revisions.

// unfiledFolder is the public folder that has no row (S11, D79-09).
const unfiledFolder = "unfiled$public"

// emailAppliedText is the Info of a folder or a sendable template.
const emailAppliedText = "Applied by SalesCompel and returned on retrieve."

var apiVersionPattern = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4})?$`)

// emailState is what validate knows of this deploy's email components, keyed
// by asciiLower names as the tables' unique indexes compare them.
// A name this deploy's destructiveChangesPre.xml deletes is held with the
// value "": absent, whatever the tables still hold during validation.
type emailState struct {
	folders   map[string]string // folder -> its type, folders this deploy validated
	templates map[string]string // developer name -> folder, this deploy
	gone      map[string]bool   // folders the pre-deploy list deletes
}

func (s *Snapshot) emailState() *emailState {
	if s.email == nil {
		s.email = &emailState{folders: map[string]string{}, templates: map[string]string{}, gone: map[string]bool{}}
	}
	return s.email
}

// preDeleted records what a delete in the pre-deploy list removes before the
// components are written: the folder (when folder != "") and the templates,
// each named F/T.
func (s *Snapshot) preDeleted(folder string, templates []string) {
	st := s.emailState()
	if folder != "" {
		key := asciiLower(folder)
		st.folders[key], st.gone[key] = "", true
	}
	for _, t := range templates {
		if _, name, ok := strings.Cut(t, "/"); ok {
			st.templates[asciiLower(name)] = ""
		}
	}
}

// asciiLower lower-cases as lower(x COLLATE "C") does: ASCII letters only.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}

func emailApplied(c mdapi.Component) mdapi.DeployMessage {
	m := message(c)
	m.ProblemType = "Info"
	m.Problem = emailAppliedText
	return m
}

// emailFolder validates a folder file, Classic (EmailFolder) or Lightning
// (EmailTemplateFolder). Both register a folder row under the same access
// rules (D79-08, D79-09), so a template inside either deploys. A name is one
// folder: a folder of the other type with that name in any case, stored or
// earlier in this deploy, refuses this one.
func emailFolder(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	raw := s.Files[c.FileName]
	f, root, err := emailtemplate.ParseFolder(raw)
	if err != nil {
		return failure(c, "Invalid "+c.Type+": "+err.Error())
	}
	if root != c.Type {
		return failure(c, "Invalid "+c.Type+": root element is "+root)
	}
	if asciiLower(c.FullName) == unfiledFolder {
		return failure(c, unfiledFolder+" is the public folder and can't be deployed.")
	}
	if strings.TrimSpace(f.Name) == "" || utf8.RuneCountInString(f.Name) > 80 {
		return failure(c, "In field: name - an email folder needs a name of at most 80 characters.")
	}
	access := f.AccessType
	if access == "" {
		// No accessType: no one but View All Data and Modify All Data reads
		// its templates (D79-08 fails closed).
		access = "Hidden"
	}
	switch access {
	case "Public", "PublicInternal", "Shared", "Hidden":
	default:
		return failure(c, "In field: accessType - unknown value "+access)
	}
	switch f.PublicFolderAccess {
	case "", "ReadOnly", "ReadWrite":
	default:
		return failure(c, "In field: publicFolderAccess - unknown value "+f.PublicFolderAccess)
	}
	st := s.emailState()
	kind, seen := st.folders[asciiLower(c.FullName)]
	if !seen {
		if kind, err = storedFolderType(ctx, s.Tx, s.Tenant, c.FullName); err != nil {
			return failure(c, err.Error())
		}
	}
	if kind != "" && kind != c.Type {
		return failure(c, fmt.Sprintf("A folder named %s already exists as an %s.", c.FullName, kind))
	}
	st.folders[asciiLower(c.FullName)] = c.Type
	delete(st.gone, asciiLower(c.FullName))
	return []mdapi.DeployMessage{emailApplied(c)}, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		stored, _, err := storeBytes(ctx, tx, s.Tenant, s.User, c, raw)
		if err != nil {
			return false, false, err
		}
		changed, created, err := putEmailFolder(ctx, tx, s.Tenant, s.User, c.FullName, f.Name, access, f.PublicFolderAccess)
		if err != nil {
			return false, false, err
		}
		// A rename that changes only the case reaches the stored rows and
		// the folder's templates.
		settled, err := settleEmailFolderCase(ctx, tx, s.Tenant, s.User, c)
		if err == nil && (changed || settled) {
			err = bumpSetupRevision(ctx, tx, s.Tenant)
		}
		return stored || changed || settled, created, err
	}}
}

// emailTemplate validates an EmailTemplate pair: FullName F/T, FileName the
// content file, the -meta.xml file beside it.
func emailTemplate(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	folder, name, ok := strings.Cut(c.FullName, "/")
	if !ok || folder == "" || name == "" || strings.Contains(name, "/") {
		return failure(c, "Invalid email template name: "+c.FullName)
	}
	raw, content := s.Files[c.FileName+"-meta.xml"], s.Files[c.FileName]
	m, err := emailtemplate.ParseMeta(raw)
	if err != nil {
		return failure(c, "Invalid EmailTemplate: "+err.Error())
	}
	if problem := checkEmailTemplate(name, m, content); problem != "" {
		return failure(c, problem)
	}
	st := s.emailState()
	if asciiLower(folder) == unfiledFolder {
		folder = unfiledFolder
	} else if st.gone[asciiLower(folder)] && st.folders[asciiLower(folder)] == "" {
		return failure(c, "Cannot find folder: "+folder)
	} else if st.folders[asciiLower(folder)] == "" {
		var found bool
		err := s.Tx.QueryRow(ctx, `select exists(select from sc_setup.email_folders where tenant_id=$1 and lower(developer_name collate "C")=lower($2::text collate "C"))`, s.Tenant, folder).Scan(&found)
		if err != nil {
			return failure(c, err.Error())
		}
		if !found {
			return failure(c, "Cannot find folder: "+folder)
		}
	}
	// DeveloperName is unique in the org (S3): a template of that name in
	// another folder, stored or earlier in this deploy, refuses this one.
	key := asciiLower(name)
	taken, seen := st.templates[key]
	if !seen {
		var stored string
		err := s.Tx.QueryRow(ctx, `select folder_name from sc_setup.email_templates where tenant_id=$1 and lower(developer_name collate "C")=lower($2::text collate "C")`, s.Tenant, name).Scan(&stored)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return failure(c, err.Error())
		}
		taken = asciiLower(stored)
	}
	if taken != "" && taken != asciiLower(folder) {
		return failure(c, fmt.Sprintf("An email template named %s already exists.", name))
	}
	st.templates[key] = asciiLower(folder)
	row := templateRow{folder: folder, name: name, meta: m, content: content}
	return emailTemplateMessages(c, m), &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		changed, created, err := putEmailTemplate(ctx, tx, s.Tenant, s.User, row)
		if err != nil {
			return false, false, err
		}
		// The stored -meta.xml bytes replace a row an earlier deploy left
		// under the same name in any case, holding the content file
		// (D79-19) or another case's bytes.
		stored, err := storeEmailTemplate(ctx, tx, s.Tenant, s.User, c, raw, name)
		if err == nil && (changed || stored) {
			err = bumpSetupRevision(ctx, tx, s.Tenant)
		}
		return stored || changed, created, err
	}}
}

// emailBodyMax is the length of EmailTemplate.Body and HtmlValue in characters.
const emailBodyMax = 384000

// checkEmailTemplate refuses what the columns can't hold.
func checkEmailTemplate(name string, m emailtemplate.Meta, content []byte) string {
	switch {
	case utf8.RuneCountInString(name) > 80:
		return "The email template name " + name + " is longer than 80 characters."
	case strings.TrimSpace(m.Name) == "" || utf8.RuneCountInString(m.Name) > 80:
		return "In field: name - an email template needs a name of at most 80 characters."
	case utf8.RuneCountInString(m.Subject) > 1000:
		return "In field: subject - at most 1000 characters."
	case utf8.RuneCountInString(m.Description) > 4000:
		return "In field: description - at most 4000 characters."
	case m.APIVersion != "" && !apiVersionPattern.MatchString(m.APIVersion):
		return "In field: apiVersion - not a version number: " + m.APIVersion
	case !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0:
		return "The content file of an email template must be UTF-8 text."
	case utf8.RuneCount(content) > emailBodyMax:
		return "The content file of an email template holds at most 384000 characters."
	case utf8.RuneCountInString(m.TextOnly) > emailBodyMax:
		return "In field: textOnly - at most 384000 characters."
	}
	return ""
}

// emailTemplateMessages: Info for a template that can be sent, and a Warning
// for each part that is stored but not sent (D79-05, G79-01 to G79-04).
func emailTemplateMessages(c mdapi.Component, m emailtemplate.Meta) []mdapi.DeployMessage {
	var ms []mdapi.DeployMessage
	switch {
	case m.Type == "visualforce":
		ms = append(ms, warning(c, "Visualforce email templates are stored and returned on retrieve, but not sent."))
	case m.UIType != "Aloha":
		ms = append(ms, warning(c, "Lightning email templates are stored and returned on retrieve, but not sent yet."))
	default:
		ms = append(ms, emailApplied(c))
	}
	if strings.TrimSpace(m.Letterhead) != "" {
		ms = append(ms, warning(c, "The letterhead "+strings.TrimSpace(m.Letterhead)+" is stored but not applied to sent emails."))
	}
	if m.HasAttachments {
		ms = append(ms, warning(c, "Template attachments are stored but not sent."))
	}
	return ms
}

func bumpSetupRevision(ctx context.Context, tx pgx.Tx, tenant string) error {
	_, err := tx.Exec(ctx, "update sc_setup.revisions set revision=revision+1 where tenant_id=$1", tenant)
	return err
}

// lookupEmailFolder finds a folder row by developer name, as the unique index
// compares it.
func lookupEmailFolder(ctx context.Context, tx pgx.Tx, tenant, name string) (id, developerName string, found bool, err error) {
	err = tx.QueryRow(ctx, `select id,developer_name from sc_setup.email_folders where tenant_id=$1 and lower(developer_name collate "C")=lower($2::text collate "C")`, tenant, name).Scan(&id, &developerName)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	return id, developerName, err == nil, err
}

// putEmailFolder inserts the folder row or updates it in place, keeping its ID.
func putEmailFolder(ctx context.Context, tx pgx.Tx, tenant, user, developerName, label, access, publicAccess string) (changed, created bool, err error) {
	id, _, found, err := lookupEmailFolder(ctx, tx, tenant, developerName)
	if err != nil {
		return false, false, err
	}
	if found {
		tag, err := tx.Exec(ctx, `update sc_setup.email_folders set developer_name=$3,name=$4,access_type=$5,public_folder_access=nullif($6::text,''),modified_by=$7,modified_at=now()
 where tenant_id=$1 and id=$2 and (developer_name,name,access_type,public_folder_access) is distinct from ($3::text,$4::text,$5::text,nullif($6::text,''))`, tenant, id, developerName, label, access, publicAccess, user)
		return tag.RowsAffected() > 0, false, err
	}
	if id, err = recordid.New("00l"); err != nil {
		return false, false, err
	}
	_, err = tx.Exec(ctx, `insert into sc_setup.email_folders(tenant_id,id,developer_name,name,access_type,public_folder_access,modified_by) values($1,$2,$3,$4,$5,nullif($6::text,''),$7)`,
		tenant, id, developerName, label, access, publicAccess, user)
	return err == nil, err == nil, err
}

// templateRow is what validate decided for one template row.
type templateRow struct {
	folder, name string
	meta         emailtemplate.Meta
	content      []byte
}

// parts places the content file by type (D79-05): text in body; html and
// custom in html_value, with textOnly in body; visualforce in markup; a
// Lightning (SFX) template in html_value.
func (r templateRow) parts() (body, html, markup any) {
	text := string(r.content)
	var textOnly any
	if r.meta.TextOnly != "" {
		textOnly = r.meta.TextOnly
	}
	switch {
	case r.meta.UIType != "Aloha":
		return textOnly, text, nil
	case r.meta.Type == "text":
		return text, nil, nil
	case r.meta.Type == "visualforce":
		return nil, nil, text
	default:
		return textOnly, text, nil
	}
}

// putEmailTemplate inserts the template row or updates it in place, keeping
// its ID. FolderId is the folder row's ID, or the Organization ID for
// unfiled$public (D79-09).
func putEmailTemplate(ctx context.Context, tx pgx.Tx, tenant, user string, r templateRow) (changed, created bool, err error) {
	var folderID, emailFolderID any
	folderName := unfiledFolder
	if r.folder == unfiledFolder {
		var org string
		if err = tx.QueryRow(ctx, "select id from sc_setup.organization where tenant_id=$1", tenant).Scan(&org); err != nil {
			return false, false, err
		}
		folderID = org
	} else {
		id, developerName, found, err := lookupEmailFolder(ctx, tx, tenant, r.folder)
		if err != nil {
			return false, false, err
		}
		if !found {
			return false, false, fmt.Errorf("email folder %s is missing", r.folder)
		}
		folderID, emailFolderID, folderName = id, id, developerName
	}
	var id, storedFolder string
	err = tx.QueryRow(ctx, `select id,folder_name from sc_setup.email_templates where tenant_id=$1 and lower(developer_name collate "C")=lower($2::text collate "C")`, tenant, r.name).Scan(&id, &storedFolder)
	exists := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, false, err
	}
	if exists && asciiLower(storedFolder) != asciiLower(folderName) {
		return false, false, fmt.Errorf("an email template named %s already exists", r.name)
	}
	if !exists {
		if id, err = recordid.New("00X"); err != nil {
			return false, false, err
		}
	}
	m := r.meta
	body, html, markup := r.parts()
	args := []any{tenant, id, folderName, folderID, emailFolderID, r.name, m.Name, m.Type, m.UIType, m.Available,
		m.Subject, body, html, markup, r.content, m.Encoding, m.Description, m.RelatedEntityType, strings.TrimSpace(m.Letterhead), m.APIVersion, m.HasAttachments, user}
	if exists {
		tag, err := tx.Exec(ctx, `update sc_setup.email_templates set folder_name=$3,folder_id=$4,email_folder_id=$5,developer_name=$6,name=$7,template_type=$8,ui_type=$9,is_active=$10,
 subject=nullif($11::text,''),body=$12,html_value=$13,markup=$14,content=$15,encoding=nullif($16::text,''),description=nullif($17::text,''),related_entity_type=nullif($18::text,''),
 letterhead=nullif($19::text,''),api_version=nullif($20::text,'')::numeric,has_attachments=$21,modified_by=$22,modified_at=now()
 where tenant_id=$1 and id=$2 and (folder_name,folder_id,email_folder_id,developer_name,name,template_type,ui_type,is_active,subject,body,html_value,markup,content,encoding,description,related_entity_type,letterhead,api_version,has_attachments)
 is distinct from ($3::text,$4::varchar,$5::varchar,$6::varchar,$7::varchar,$8::text,$9::text,$10::boolean,nullif($11::text,''),$12::text,$13::text,$14::text,$15::bytea,nullif($16::text,''),nullif($17::text,''),nullif($18::text,''),nullif($19::text,''),nullif($20::text,'')::numeric,$21::boolean)`, args...)
		return tag.RowsAffected() > 0, false, err
	}
	_, err = tx.Exec(ctx, `insert into sc_setup.email_templates(tenant_id,id,folder_name,folder_id,email_folder_id,developer_name,name,template_type,ui_type,is_active,subject,body,html_value,markup,content,encoding,description,related_entity_type,letterhead,api_version,has_attachments,created_by,modified_by)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11::text,''),$12,$13,$14,$15,nullif($16::text,''),nullif($17::text,''),nullif($18::text,''),nullif($19::text,''),nullif($20::text,'')::numeric,$21,$22,$22)`, args...)
	return err == nil, err == nil, err
}
