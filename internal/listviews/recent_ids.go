package listviews

import (
	"regexp"
	"strings"

	"salescompel/internal/soql"
)

// recentID is the form of a stored record id: 15 or 18 letters and digits.
var recentID = regexp.MustCompile(`^[A-Za-z0-9]{15}([A-Za-z0-9]{3})?$`)

// RecentTemplate is v with only its newest recent id, for the query text that
// is parsed before ExpandRecent puts all of them into the tree. A view with at
// most one recent id is returned as it is.
func RecentTemplate(v View) View {
	if v.Builtin == "Recent" && len(v.RecentIDs) > 1 {
		v.RecentIDs = v.RecentIDs[:1]
	}
	return v
}

// ExpandRecent puts every id of ids into the one Id IN list of q, the parsed
// query that Compile wrote for RecentTemplate of a Recent view whose recent
// ids are ids. SOQL allows 4,000 characters of WHERE clause text, and the 200
// ids a Recent list may hold take more; they are the store's own ids, never
// request text, so they go into the tree, where the binder still checks each
// value against the Id field and the IN list limit. An id of another form, or
// a tree without exactly one such list holding ids[0] alone, fails closed.
func ExpandRecent(q *soql.Query, ids []string) error {
	if q == nil || len(ids) == 0 {
		return integrity("query")
	}
	for _, id := range ids {
		if !recentID.MatchString(id) {
			return integrity("query")
		}
	}
	found := []*soql.In{}
	var walk func(e soql.Expr)
	walk = func(e soql.Expr) {
		switch x := e.(type) {
		case *soql.And:
			for _, item := range x.Items {
				walk(item)
			}
		case *soql.In:
			if recentList(x, ids[0]) {
				found = append(found, x)
			}
		}
	}
	walk(q.Where)
	if len(found) != 1 {
		return integrity("query")
	}
	template := found[0].Values[0]
	values := make([]soql.Literal, len(ids))
	for i, id := range ids {
		values[i] = template
		values[i].Text, values[i].Pattern = id, id
	}
	found[0].Values = values
	return nil
}

// recentList tells whether in is the list Compile writes for a Recent view
// with the one id first: Id IN ('first').
func recentList(in *soql.In, first string) bool {
	f, ok := in.Left.(*soql.FieldRef)
	if !ok || in.Not || in.Sub != nil || len(f.Path) != 1 || !strings.EqualFold(f.Path[0], "Id") {
		return false
	}
	return len(in.Values) == 1 && in.Values[0].Kind == soql.LitString && in.Values[0].Text == first
}
