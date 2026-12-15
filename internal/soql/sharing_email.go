package soql

import "salescompel/internal/metadata"

// Email access (Plan 52, spec "Access"). An EmailMessage logged as a Task is
// reachable at a level by whoever reaches that Task at it; one without a
// Task only by its creator (the storage-only owner_id). An
// EmailMessageRelation follows its EmailMessage. View and Modify All Data
// are checked by the caller.
func (s *sharer) emailClause(alias string, obj metadata.Object, level Level, depth int) string {
	if obj.Name == "EmailMessageRelation" {
		return s.linked(alias, "EmailMessage", "email_message_id", level, depth)
	}
	owner := "(" + alias + ".activity_id IS NULL AND " + alias + ".owner_id=" + s.userParam() + ")"
	return "(" + s.linked(alias, "Task", "activity_id", level, depth) + " OR " + owner + ")"
}

// linked admits alias when the name record its column col points to is
// admitted at level. Without the object permission for level on name it
// admits nothing.
func (s *sharer) linked(alias, name, col string, level Level, depth int) string {
	o, ok := s.object(name)
	perms := s.p.Perms.Object(name)
	if !ok || !perms.Read || level != LevelRead && !perms.Edit {
		return "FALSE"
	}
	if c := s.parent(alias, col, o, level, depth); c != "" {
		return c
	}
	return alias + "." + col + " IS NOT NULL"
}
