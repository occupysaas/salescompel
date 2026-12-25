package uiapi

import (
	"strings"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// stampFields are the record columns a Record carries besides its fields
// (D99-17, D99-19, D99-20), selected only where the describe has them.
var stampFields = []string{"RecordTypeId", "SystemModstamp", "LastModifiedById", "LastModifiedDate"}

// RecordQuery builds the syntax tree that reads the records ids of object
// with the given paths (D99-10). It never builds query text: every selected
// name is a canonical name from d, the caller's describe, and every id is a
// string literal.
//
// The paths should have passed CheckPaths. As a second line of defence each
// path is walked again through d, as CheckPaths walks it, and left out when
// its object is not object or when the walk fails; what is selected is the
// walked, canonical path. A field missing from d is never selected.
//
// The select list holds Id, then each path, then the Id of every parent
// record a path passes through (and its Type where that hop is
// name-traversable, so the nested Record can name its object), then
// RecordTypeId, SystemModstamp, LastModifiedById and LastModifiedDate where
// the root's describe has them. Names are deduplicated without regard to
// case; the first spelling is kept. The Id and Type of a parent are selected
// only where that parent's describe has them. For an object d does not
// describe, RecordQuery returns nil: there is nothing the caller may read.
func RecordQuery(object string, ids []string, paths []Path, d Describer, forView bool) *soql.Query {
	root, visible := d(object)
	if !visible {
		return nil
	}
	sel := selection{seen: map[string]bool{}}
	sel.add([]string{"Id"})
	type checked struct {
		hops    []string
		parents []parent
	}
	var kept []checked
	for _, p := range paths {
		hops, ok := recheck(object, p, d)
		if !ok {
			continue
		}
		kept = append(kept, checked{hops, parentsOf(root, hops, d)})
		sel.add(hops)
	}
	for _, c := range kept {
		for k := 1; k < len(c.hops) && k <= len(c.parents); k++ {
			prefix, par := c.hops[:k], c.parents[k-1]
			if f, ok := fieldOf(par.obj, "Id"); ok {
				sel.add(append(append([]string(nil), prefix...), f.Name))
			}
			if f, ok := fieldOf(par.obj, "Type"); ok && par.name {
				sel.add(append(append([]string(nil), prefix...), f.Name))
			}
		}
	}
	for _, name := range stampFields {
		if f, ok := fieldOf(root, name); ok {
			sel.add([]string{f.Name})
		}
	}
	values := make([]soql.Literal, 0, len(ids))
	for _, id := range ids {
		values = append(values, stringLiteral(id))
	}
	return &soql.Query{
		ForView: forView,
		Select:  sel.items,
		From:    soql.Name(root.Name),
		Where:   &soql.In{Left: &soql.FieldRef{Path: []string{"Id"}}, Values: values},
	}
}

// recheck is the second line of defence RecordQuery and BuildRecord share:
// p must be a path of object, within the name grammar and the hop limit,
// and walk through d as CheckPaths walks it. It returns the walked,
// canonical hops.
func recheck(object string, p Path, d Describer) ([]string, bool) {
	if !strings.EqualFold(p.Object, object) || len(p.Hops) == 0 {
		return nil, false
	}
	if _, err := nameSegments(p.String()); err != nil {
		return nil, false
	}
	walked, ok := walk(object, append([]string{p.Object}, p.Hops...), d)
	if !ok {
		return nil, false
	}
	return walked.Hops, true
}

// selection collects select items without duplicates, ignoring case.
type selection struct {
	items []soql.SelectItem
	seen  map[string]bool
}

func (s *selection) add(path []string) {
	key := strings.ToLower(strings.Join(path, "."))
	if s.seen[key] {
		return
	}
	s.seen[key] = true
	s.items = append(s.items, &soql.FieldRef{Path: append([]string(nil), path...)})
}

// parent is the object a relationship hop leads to, as the caller sees it;
// name marks the generic name object of a name-traversable hop.
type parent struct {
	obj  records.Object
	name bool
}

// parentsOf gives, for each relationship hop of a walked path, the object it
// leads to. It follows hops as walk does and stops where walk would fail.
func parentsOf(root records.Object, hops []string, d Describer) []parent {
	var out []parent
	cur := root
	for _, hop := range hops[:len(hops)-1] {
		f, ok := relationship(cur, hop)
		if !ok {
			return out
		}
		if metadata.NameTraversable(cur.Name, f.Name) {
			cur = metadata.NameObject(f)
			out = append(out, parent{cur, true})
			continue
		}
		if len(f.ReferenceTo) == 0 {
			return out
		}
		if cur, ok = d(f.ReferenceTo[0]); !ok {
			return out
		}
		out = append(out, parent{cur, false})
	}
	return out
}

// fieldOf finds the field of o called name, ignoring case.
func fieldOf(o records.Object, name string) (metadata.Field, bool) {
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return metadata.Field{}, false
}

// stringLiteral builds a string literal the way the parser does: Text is the
// value, Pattern its LIKE encoding, in which a backslash is doubled.
func stringLiteral(v string) soql.Literal {
	return soql.Literal{Kind: soql.LitString, Text: v, Pattern: strings.ReplaceAll(v, `\`, `\\`)}
}
