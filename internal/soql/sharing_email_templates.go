package soql

import "salescompel/internal/metadata"

// emailTemplateClause is the read rule of EmailTemplate (Plan 79, D79-08).
// Every API user reads a template in unfiled$public (no folder row) or in a
// folder whose access type is Public or PublicInternal. A Shared or Hidden
// folder admits nobody: its sharedTo is stored, not enforced (G79-05), so
// only View All Data and Modify All Data read those templates. Templates are
// written only by Metadata API deploys, never as records, so Edit and Delete
// admit nothing, whatever the caller's permissions.
func (s *sharer) emailTemplateClause(alias string, obj metadata.Object, level Level) string {
	if level != LevelRead {
		return "FALSE"
	}
	if s.p.Perms.Bypass(obj.Name, false) {
		return ""
	}
	return "(" + alias + ".email_folder_id IS NULL OR EXISTS(SELECT 1 FROM sc_setup.email_folders ef WHERE ef.tenant_id=" + alias +
		".tenant_id AND ef.id=" + alias + ".email_folder_id AND ef.access_type IN ('Public','PublicInternal')))"
}
