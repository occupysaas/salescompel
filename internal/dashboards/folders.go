package dashboards

import "salescompel/internal/policy"

// spec: fld-02
func canView(p policy.Principal, d Dashboard) bool {
	return p.Perms.System().RunReports && (d.Folder == "Public" || d.OwnerID == p.User)
}
func canCreate(p policy.Principal, folder string) bool {
	s := p.Perms.System()
	return s.CreateCustomizeDashboards && (folder == "Private" || (folder == "Public" && s.ManageDashbdsInPubFolders))
}
func canEdit(p policy.Principal, d Dashboard) bool {
	return canCreate(p, d.Folder) && (d.Folder == "Public" || d.OwnerID == p.User)
}
func canMove(p policy.Principal, d Dashboard, folder string) bool {
	return canEdit(p, d) && canCreate(p, folder) && (folder == d.Folder || p.Perms.System().ManageDashbdsInPubFolders)
}
