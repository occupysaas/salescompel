package reports

import "salescompel/internal/policy"

// spec: fld-02
func canView(p policy.Principal, r Report) bool {
	return p.Perms.System().RunReports && (r.Folder == "Public" || r.OwnerID == p.User)
}
func canCreate(p policy.Principal, folder string) bool {
	s := p.Perms.System()
	return s.CreateCustomizeReports && (folder == "Private" || (folder == "Public" && s.ManageReportsInPubFolders))
}
func canEdit(p policy.Principal, r Report) bool {
	return canCreate(p, r.Folder) && (r.Folder == "Public" || r.OwnerID == p.User)
}
func canMove(p policy.Principal, r Report, folder string) bool {
	return canEdit(p, r) && canCreate(p, folder) && (folder == r.Folder || p.Perms.System().ManageReportsInPubFolders)
}
