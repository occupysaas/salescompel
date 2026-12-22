package soql

import (
	"strings"

	"salescompel/internal/metadata"
)

// approvalClause admits approval rows (Plan 75, D75-13). Every API user
// reads the definitions. A request and its steps, work items and history
// follow the record it is about: read when the record is read. No API write
// goes through this clause; the approval runtime decides those.
func (s *sharer) approvalClause(alias string, obj metadata.Object, level Level, depth int) string {
	if level != LevelRead {
		return "FALSE"
	}
	if strings.EqualFold(obj.Name, "ProcessDefinition") || s.p.Perms.Bypass(obj.Name, false) {
		return ""
	}
	switch strings.ToLower(obj.Name) {
	case "processinstance", "processinstancehistory":
		f, ok := fieldNamed(obj, "TargetObjectId")
		if !ok {
			return "FALSE"
		}
		return s.anyParent(alias, f, LevelRead, depth)
	}
	po, ok := s.object("ProcessInstance")
	if !ok {
		return "FALSE"
	}
	if c := s.parent(alias, "process_instance_id", po, LevelRead, depth); c != "" {
		return c
	}
	return ""
}
