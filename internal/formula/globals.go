package formula

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// globalRoots maps the supported global names, in lower case, to their
// catalog objects. $System is a literal.
var globalRoots = map[string]string{
	"user": "User", "profile": "Profile", "userrole": "UserRole", "organization": "Organization", "system": "System",
}

// userJoins names the User field that leads to each object read through the
// running user's row.
var userJoins = map[string]string{"Profile": "ProfileId", "UserRole": "UserRoleId"}

// globalRef is what emit needs for a global: every identifier is sanitized
// at check time, so emit does not need the snapshot.
type globalRef struct {
	root   string // canonical global name
	field  metadata.Field
	column string // the field's column
	table  string // the global object's table
	users  string // the User table
	join   string // the User column that leads to table (Profile, UserRole)
}

func (f *frame) global(x *Global, t *typedNode, pick bool) {
	start := f.index[x.Pos()]
	// Token start is the $, start+1 the root, then a dot before each part.
	partPos := func(i int) Pos { return f.tokens[start+1+2*i].pos }
	if isCredentialRoot(x.Parts[0]) {
		f.fail(x.Pos(), CodeUnsupportedFunction, credentialOutsideHeader)
		return
	}
	root, ok := globalRoots[strings.ToLower(x.Parts[0])]
	if !ok {
		f.fail(x.Pos(), CodeUnsupportedFunction, "Global $%s is not supported yet", x.Parts[0])
		return
	}
	if len(x.Parts) > 2 {
		f.fail(x.Pos(), CodeUnsupportedFunction, "Global $%s is not supported yet: relationship paths below a global", strings.Join(x.Parts, "."))
		return
	}
	name := x.Parts[1]
	if root == "System" {
		if !strings.EqualFold(name, "OriginDateTime") {
			f.missing(partPos(1), name)
			return
		}
		t.typ = TDateTime
		t.global = &globalRef{root: root}
		return
	}
	obj, err := f.snap.Object(root)
	if err != nil {
		f.fail(x.Pos(), CodeUnsupportedFunction, "Global $%s is not supported yet", x.Parts[0])
		return
	}
	g := &globalRef{root: root, table: obj.TableSQL()}
	field, err := f.snap.Field(root, name)
	if err != nil {
		f.missing(partPos(1), name)
		return
	}
	if field.Column == "" || field.Formula != nil || field.Compound() {
		f.fail(partPos(1), CodeUnsupportedFieldType, "Field %s has no stored value, so a global can't read it yet", field.Name)
		return
	}
	typ, ok := fieldTypes[field.Kind()]
	if !ok {
		f.fail(partPos(1), CodeUnsupportedFieldType, "Field type %s is not supported yet", field.Kind())
		return
	}
	if typ == TPicklist && !pick {
		f.fail(partPos(1), CodePicklistUsage, "Field %s is a picklist field. Picklist fields are only supported in certain functions.", field.Name)
		return
	}
	if f.snap.MultiCurrency && field.Kind() == fieldtype.Currency {
		// As a parent's currency field, it is in another record's currency.
		f.fail(partPos(1), CodeCurrencyCrossObject, "Cross-object currency fields are not supported yet")
		return
	}
	g.field, g.column = field, pgx.Identifier{field.Column}.Sanitize()
	if root != "Organization" {
		users, err := f.snap.Object("User")
		if err != nil {
			f.fail(x.Pos(), CodeUnsupportedFunction, "Global $%s is not supported yet", x.Parts[0])
			return
		}
		g.users = users.TableSQL()
	}
	if joinName, ok := userJoins[root]; ok {
		join, err := f.snap.Field("User", joinName)
		if err != nil || join.Column == "" || len(join.ReferenceTo) != 1 || !strings.EqualFold(join.ReferenceTo[0], root) {
			f.missing(x.Pos(), joinName)
			return
		}
		g.join = pgx.Identifier{join.Column}.Sanitize()
	}
	t.typ = typ
	t.global = g
	f.out.ReadsUser = true
}

// sql is a scalar subquery of the global's value: the running user's row,
// a row it leads to, or the tenant's organization row. Each filters on the
// bound tenant as well as row-level security; no row reads as NULL.
func (g *globalRef) sql(r Resolver) string {
	switch g.root {
	case "System":
		return "'1900-01-01 00:00:00+00'::timestamptz"
	case "Organization":
		return "(SELECT o." + g.column + " FROM " + g.table + " o WHERE o.tenant_id=" + r.Tenant() + ")"
	case "User":
		return "(SELECT u." + g.column + " FROM " + g.users + " u WHERE u.tenant_id=" + r.Tenant() + " AND u.id=" + r.User() + ")"
	}
	tenant := r.Tenant()
	return "(SELECT p." + g.column + " FROM " + g.users + " u JOIN " + g.table + " p ON p.tenant_id=u.tenant_id AND p.id=u." + g.join +
		" WHERE u.tenant_id=" + tenant + " AND u.id=" + r.User() + " AND p.tenant_id=" + tenant + ")"
}
