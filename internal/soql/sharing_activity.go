package soql

import "salescompel/internal/metadata"

func (s *sharer) activityClause(alias string, obj metadata.Object, level Level, depth int) string {
	parent := func(name string, access Level) string {
		field, ok := fieldNamed(obj, name)
		if !ok {
			return "FALSE"
		}
		return s.anyParent(alias, field, access, depth)
	}
	owner := alias + ".owner_id=" + s.userParam()
	if obj.Name == "Note" {
		return "(CASE WHEN " + alias + ".is_private THEN " + owner + " ELSE " + parent("ParentId", level) + " END)"
	}

	if level == LevelDelete {
		level = LevelEdit
	}
	who := parent("WhoId", level)
	if level == LevelEdit {
		who = "(" + alias + ".what_id IS NULL AND " + who + ")"
	}
	related := "(" + parent("WhatId", level) + " OR " + who + ")"
	if obj.Name == "Event" {
		related = "(NOT " + alias + ".is_private AND " + related + ")"
	}
	return "(" + owner + " OR " + related + ")"
}
