package soql

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
)

// TestEmailTemplateClauseByLevel: a standard user reads templates without a
// folder row (unfiled$public) or in a Public or PublicInternal folder of
// the same tenant; View All Data and Modify All Data read every template;
// nobody reaches one at Edit or Delete (Plan 79, D79-08).
func TestEmailTemplateClauseByLevel(t *testing.T) {
	std := policytest.StandardUser(metadata.StandardObjects())
	viewAll := policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true, ViewAllData: true}})
	modifyAll := policytest.Admin()
	got, _ := clauseFor(sharingPrincipal(std, nil), "EmailTemplate", LevelRead)
	for _, want := range []string{"r.email_folder_id IS NULL OR", "FROM sc_setup.email_folders ef", "ef.tenant_id=r.tenant_id", "ef.id=r.email_folder_id", "ef.access_type IN ('Public','PublicInternal')"} {
		if !strings.Contains(got, want) {
			t.Errorf("standard read: missing %q in %s", want, got)
		}
	}
	for _, absent := range []string{"Shared", "Hidden"} {
		if strings.Contains(got, absent) {
			t.Errorf("standard read admits %s: %s", absent, got)
		}
	}
	for name, perms := range map[string]policy.Permissions{"View All Data": viewAll, "Modify All Data": modifyAll} {
		if got, _ := clauseFor(sharingPrincipal(perms, nil), "EmailTemplate", LevelRead); got != "" {
			t.Errorf("%s read: want no clause, got %s", name, got)
		}
	}
	for name, perms := range map[string]policy.Permissions{"standard": std, "View All Data": viewAll, "Modify All Data": modifyAll} {
		for _, level := range []Level{LevelEdit, LevelDelete} {
			if got, _ := clauseFor(sharingPrincipal(perms, nil), "EmailTemplate", level); got != "FALSE" {
				t.Errorf("%s level %d: want FALSE, got %s", name, level, got)
			}
		}
	}
}

// TestEmailLinkedFileClauseSkipsEmailMessage: a document's links admit the
// readers of the records they name, but not of an EmailMessage, so a file
// linked to a logged email is not readable through the email (Plan 79,
// D79-13, G79-12). Account stays a target, so the check is not vacuous.
func TestEmailLinkedFileClauseSkipsEmailMessage(t *testing.T) {
	p := sharingPrincipal(policytest.StandardUser(metadata.StandardObjects()), map[string]string{"Account": "None"})
	for _, object := range []string{"ContentDocument", "ContentVersion", "ContentDocumentLink"} {
		got, args := clauseFor(p, object, LevelRead)
		if slices.Contains(args, any("02s")) || strings.Contains(got, `"email_messages"`) {
			t.Errorf("%s: a link to an EmailMessage admits its readers: %s %v", object, got, args)
		}
		if !slices.Contains(args, any("001")) {
			t.Errorf("%s: no Account link term: %s %v", object, got, args)
		}
	}
}
