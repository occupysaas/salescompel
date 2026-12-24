package duplicates

import (
	"slices"
	"strings"

	"salescompel/internal/metadata"
)

// quote escapes text for a SOQL string literal.
func quote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\n", `\n`, "\r", `\r`).Replace(s)
}

// like escapes text for a SOQL LIKE pattern.
func like(s string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func prefix(s string, n int) string {
	if rs := []rune(s); len(rs) > n {
		return string(rs[:n])
	}
	return s
}

// candidates are the WHERE clauses that find the records worth comparing with
// the saved record: one AND group per group of the matching rule, narrowed by
// what an existing record must at least share with the saved one (the same
// text for an exact field, the first letters for a fuzzy one). It plays the
// part match keys play in Salesforce. Each group is searched on its own, so a
// broad group can't use up the candidates of a selective one. None means
// nothing can match.
func candidates(target metadata.Object, r MatchingRule, saved []string) []string {
	var first string
	for i, item := range r.Items {
		if item.Method == FirstName {
			first = firstName(saved[i])
		}
	}
	var out []string
	for _, group := range r.groups {
		lenient := r.Standard && slices.ContainsFunc(group, func(n int) bool { return r.Items[n-1].Method == email })
		var parts []string
		possible := true
		for _, n := range group {
			item, v := r.Items[n-1], saved[n-1]
			name := item.Method == FirstName || item.Method == LastName
			text, filterable := narrowable(target, item.Field)
			switch {
			case v == "" && lenient && name:
			case v == "" && !item.MatchBlanks:
				possible = false
			case !filterable:
			case v == "":
				parts = append(parts, item.Field+" = null")
			case lenient && name:
			case !text:
				parts = append(parts, item.Field+" != null")
			default:
				parts = append(parts, narrow(item, v, r.Standard, first))
			}
		}
		if !possible {
			continue
		}
		if len(parts) == 0 {
			return []string{"Id != null"} // a group with nothing to narrow by: compare with every record
		}
		if clause := "(" + strings.Join(parts, " AND ") + ")"; !slices.Contains(out, clause) {
			out = append(out, clause)
		}
	}
	return out
}

// narrowable reports whether a field can be filtered on, and whether it
// holds text that LIKE and a quoted literal can be used with.
func narrowable(o metadata.Object, path string) (text, filterable bool) {
	if strings.Contains(path, ".") {
		return true, true // a parent's field; the standard rules use only its name
	}
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, path) {
			return slices.Contains([]string{"string", "email", "phone", "url", "picklist"}, f.Type), f.Filterable
		}
	}
	return false, false
}

func narrow(item Item, v string, standard bool, first string) string {
	any := item.Field + " != null"
	raw := strings.ToLower(strings.TrimSpace(v))
	// A narrowing the saved value itself would not pass (its text has an
	// accent or punctuation the comparison drops) is left out, so a record
	// with the same text is always a candidate.
	starts := func(own string, others ...string) string {
		if own == "" || !strings.HasPrefix(raw, own) {
			return any
		}
		alternatives := []string{item.Field + " LIKE '" + like(own) + "%'"}
		for _, l := range others {
			if l != "" && l != own {
				alternatives = append(alternatives, item.Field+" LIKE '"+like(l)+"%'")
			}
		}
		return "(" + strings.Join(alternatives, " OR ") + ")"
	}
	contains := func(own string, others ...string) string {
		if own == "" || !strings.Contains(raw, own) {
			return any
		}
		alternatives := []string{item.Field + " LIKE '%" + like(own) + "%'"}
		for _, l := range others {
			alternatives = append(alternatives, item.Field+" LIKE '%"+like(l)+"%'")
		}
		return "(" + strings.Join(alternatives, " OR ") + ")"
	}
	switch item.Method {
	case Exact, email:
		return item.Field + " = '" + quote(v) + "'"
	case websiteURL:
		return contains(website(v))
	case FirstName:
		if !standard { // a standard rule also compares the names swapped
			initials := variantInitials(firstName(v))
			if len(initials) > 0 {
				return starts(initials[0], initials[1:]...)
			}
		}
	case LastName:
		if standard {
			return starts(prefix(lastName(v), 1), prefix(first, 1))
		}
		return starts(prefix(lastName(v), 1))
	case CompanyName:
		ws := strings.Fields(companyName(v))
		if len(ws) == 0 {
			return any
		}
		if len(ws) > 1 { // an existing record may hold the acronym
			var initials strings.Builder
			for _, w := range ws {
				initials.WriteString(prefix(w, 1))
			}
			return contains(prefix(ws[0], 3), initials.String())
		}
		if len([]rune(ws[0])) <= 5 { // the saved name may be an acronym itself
			return any
		}
		return contains(prefix(ws[0], 3))
	case City:
		return starts(prefix(alnum(v), 2))
	case Zip:
		return starts(prefix(alnum(v), 3))
	}
	return any
}
