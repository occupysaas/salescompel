package soql

import (
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// File access (Plan 45, spec "Files and notes", API). An attachment follows
// its parent record. A document, and its versions and links, are readable
// by the document's owner and by whoever can read a record it is linked to
// or is linked as a user; editing and deleting them is the owner's. The
// links' ShareType is stored, not enforced (a recorded gap).
func (s *sharer) fileClause(alias string, obj metadata.Object, level Level, depth int) string {
	if level == LevelDelete {
		level = LevelEdit
	}
	switch obj.Name {
	case "Attachment":
		f, ok := fieldNamed(obj, "ParentId")
		if !ok {
			return "FALSE"
		}
		return s.anyParent(alias, f, level, depth)
	case "ContentDocument":
		return s.document(alias, level, depth)
	case "ContentVersion", "ContentDocumentLink":
		doc, ok := s.object("ContentDocument")
		if !ok {
			return "FALSE"
		}
		da := "sd" + itoa(depth+1)
		return "EXISTS(SELECT 1 FROM " + doc.TableSQL() + " " + da + " WHERE " + da + ".tenant_id=" + alias + ".tenant_id AND " + da + ".id=" + alias +
			".content_document_id AND " + s.document(da, level, depth+1) + ")"
	}
	return "FALSE"
}

// document admits a ContentDocument row at level.
func (s *sharer) document(alias string, level Level, depth int) string {
	own := alias + ".owner_id IN " + s.principals(alias)
	if level != LevelRead {
		return own
	}
	links, ok := s.object("ContentDocumentLink")
	f, found := fieldNamed(links, "LinkedEntityId")
	if !ok || !found {
		return own
	}
	// A link to an email gives no access (D79-13, G79-12): reading the email
	// doesn't make the files linked to it readable, also not through the
	// records the email is related to.
	f.ReferenceTo = slices.DeleteFunc(slices.Clone(f.ReferenceTo), metadata.IsEmailObject)
	la := "sl" + itoa(depth+1)
	return "(" + own + " OR EXISTS(SELECT 1 FROM " + links.TableSQL() + " " + la + " WHERE " + la + ".tenant_id=" + alias + ".tenant_id AND " + la +
		".content_document_id=" + alias + ".id AND (" + la + ".linked_entity_id=" + s.userParam() + " OR " + s.anyParent(la, f, LevelRead, depth+1) + ")))"
}

// anyParent admits alias when the record its polymorphic lookup f names is
// admitted at level, for the target its key prefix gives. A target object
// the caller can't read admits nothing, and above Read neither does one the
// caller can't edit: the parent's sharing clause alone is empty, so true, for
// an ownerless or Public Read/Write parent.
func (s *sharer) anyParent(alias string, f metadata.Field, level Level, depth int) string {
	col := pgx.Identifier{f.Column}.Sanitize()
	var parts []string
	for _, name := range f.ReferenceTo {
		o, ok := s.object(name)
		if !ok || o.Prefix == "" || metadata.IsSetupObject(o.Name) || !s.p.Perms.Object(o.Name).Read {
			continue
		}
		if level != LevelRead && !s.p.Perms.Object(o.Name).Edit {
			continue
		}
		c := s.parent(alias, col, o, level, depth)
		if c == "" {
			c = "TRUE"
		}
		parts = append(parts, "(left("+alias+"."+col+",3)=$"+itoa(s.addArg(o.Prefix))+"::text AND "+c+")")
	}
	if len(parts) == 0 {
		return "FALSE"
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

func fieldNamed(o metadata.Object, name string) (metadata.Field, bool) {
	for _, f := range o.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return metadata.Field{}, false
}
