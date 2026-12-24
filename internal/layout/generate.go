package layout

import "salescompel/internal/metadata"

// Generated places fields in describe order and discovers children from the
// snapshot. Unknown objects return a zero Layout; Resolve returns their error.
func Generated(s metadata.Snapshot, object string) Layout {
	o, e := s.Object(object)
	if e != nil {
		return Layout{}
	}
	fields := make([]string, 0, len(o.Fields))
	for _, f := range o.Fields {
		fields = append(fields, f.Name)
	}
	b := Body{Version: 1, Detail: []Section{section(o.Label+" Information", 2, fields...)}, Edit: []Section{}, Related: []RelatedList{}}
	for _, r := range s.ChildRelationships(o.Name) {
		child, e := s.Object(r.ChildSObject)
		// Files get their own Notes & Attachments list and approval requests
		// their Approval History panel (Plan 75), not a generated one.
		if e != nil || metadata.IsFileObject(child.Name) || metadata.IsApprovalObject(child.Name) {
			continue
		}
		name := ""
		for _, f := range child.Fields {
			if f.NameField {
				name = f.Name
				break
			}
		}
		// Every stored object has a name field. Incomplete snapshots fail closed.
		if name == "" {
			continue
		}
		b.Related = append(b.Related, RelatedList{Relationship: r.RelationshipName, Columns: []string{name}, Sort: name, Limit: 5})
	}
	return Layout{Name: o.Label + " Layout", Object: o.Name, Body: b, Generated: true}
}
