package dryrun

import (
	"slices"
	"strings"

	"salescompel/internal/mdapi"
)

// trimmedValue returns the trimmed text of the named child of n, or "" when n
// is nil or has no such child.
func trimmedValue(n *mdapi.Node, field string) string {
	if n == nil {
		return ""
	}
	return strings.TrimSpace(n.Value(field))
}

// emailTemplateNotSent reports whether an EmailTemplate is a Visualforce or a
// Lightning (SFX) template, which SalesCompel stores but never sends.
func emailTemplateNotSent(_ string, n *mdapi.Node) bool {
	return trimmedValue(n, "type") == "visualforce" || slices.Contains([]string{"SFX", "SFX_Sample"}, trimmedValue(n, "uiType"))
}

// emailTemplatePartial reports whether an EmailTemplate names a letterhead or
// carries attachments, which are stored but not sent.
func emailTemplatePartial(_ string, n *mdapi.Node) bool {
	if n == nil {
		return false
	}
	for _, c := range n.Children {
		switch c.Name {
		case "letterhead", "attachments", "attachedDocuments":
			if strings.TrimSpace(c.Text) != "" || len(c.Children) > 0 {
				return true
			}
		}
	}
	return false
}

// emailFolderAdminsOnly reports whether an EmailFolder's access type limits
// its templates to users with View All Data or Modify All Data. The deploy
// stores a folder without accessType as Hidden (D79-08).
func emailFolderAdminsOnly(_ string, n *mdapi.Node) bool {
	if n == nil {
		return false
	}
	return slices.Contains([]string{"", "Shared", "Hidden"}, trimmedValue(n, "accessType"))
}

// emailRules are the EmailTemplate rows and the folder rows, which the deploy
// applies alike to EmailFolder and EmailTemplateFolder; first match wins.
var emailRules = []rule{
	{Type: "EmailTemplate", When: emailTemplateNotSent, Class: StoredNotEnforced, Severity: Warning, Code: "email-template-not-sent"},
	{Type: "EmailTemplate", When: emailTemplatePartial, Class: Supported, Severity: Warning, Code: "email-template-partial"},
	{Type: "EmailTemplate", Class: Supported, Severity: Info, Code: "email-template-supported"},
	{Type: "EmailFolder", When: emailFolderAdminsOnly, Class: Supported, Severity: Warning, Code: "email-folder-admins-only"},
	{Type: "EmailFolder", Class: Supported, Severity: Info, Code: "email-folder-supported"},
	{Type: "EmailTemplateFolder", When: emailFolderAdminsOnly, Class: Supported, Severity: Warning, Code: "email-folder-admins-only"},
	{Type: "EmailTemplateFolder", Class: Supported, Severity: Info, Code: "email-folder-supported"},
}
