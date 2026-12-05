package reports

import (
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func pathLabel(p Path) string {
	if p.Field.Label != "" {
		return p.Field.Label
	}
	return p.Raw
}
func readable(p Path, perms policy.Permissions) bool {
	for _, h := range p.Hops {
		if !perms.Object(h.Object.Name).Read || !perms.FieldRead(h.Object.Name, h.Field) {
			return false
		}
	}
	return perms.Object(p.Object.Name).Read && perms.FieldRead(p.Object.Name, p.Field)
}

// checkAccess resolves every saved path before executing either query.
// spec: rpt-03, rpt-07
func checkAccess(snap metadata.Snapshot, d Definition, perms policy.Permissions) (Definition, []Column, []string, error) {
	base, e := snap.Object(d.Object)
	if e != nil {
		return d, nil, nil, contract.Invalid("INVALID_FIELD", "The column "+d.Object+" is no longer available. Edit the report to remove it.")
	}
	resolve := func(raw string) (Path, error) {
		p, e := ResolvePath(snap, base, raw)
		if e != nil {
			return p, contract.Invalid("INVALID_FIELD", "The column "+raw+" is no longer available. Edit the report to remove it.")
		}
		return p, nil
	}
	required := []string{}
	for _, f := range d.Filters {
		required = append(required, f.Field)
	}
	for _, g := range d.Groupings {
		required = append(required, g.Path)
	}
	for _, m := range d.Measures {
		required = append(required, m.Path)
	}
	if d.SortPath != "" {
		required = append(required, d.SortPath)
	}
	if d.Scope == "Mine" {
		required = append(required, "OwnerId")
	}
	for _, raw := range required {
		p, e := resolve(raw)
		if e != nil {
			return d, nil, nil, e
		}
		if !readable(p, perms) {
			return d, nil, nil, accessError(pathLabel(p))
		}
	}
	if !perms.Object(base.Name).Read {
		return d, nil, nil, accessError(base.Label)
	}
	columns := []Column{}
	hidden := []string{}
	visible := []string{}
	for _, raw := range d.Columns {
		p, e := resolve(raw)
		if e != nil {
			return d, nil, nil, e
		}
		canRead := readable(p, perms)
		for _, dependency := range referencePaths(p) {
			canRead = canRead && readable(resolved(snap, d, dependency), perms)
		}
		if !canRead {
			hidden = append(hidden, raw)
			continue
		}
		visible = append(visible, raw)
		columns = append(columns, Column{raw, pathLabel(p), p.Field.Type})
	}
	d.Columns = visible
	return d, columns, hidden, nil
}
func accessError(label string) error {
	return contract.Problem(403, "INSUFFICIENT_ACCESS", "You can't use the column "+label+" in this report")
}
