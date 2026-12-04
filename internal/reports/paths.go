package reports

import (
	"regexp"
	"strings"

	"salescompel/internal/contract"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
)

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func integrity(part string) error {
	return contract.Invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid report "+part)
}

// ResolvePath follows catalog relationship names without checking user access.
// spec: rpt-02
func ResolvePath(snap metadata.Snapshot, base metadata.Object, raw string) (Path, error) {
	p := Path{Raw: raw}
	parts := strings.Split(raw, ".")
	if len(parts) > 3 {
		return Path{}, integrity("path")
	}
	for _, part := range parts {
		if !identifier.MatchString(part) {
			return Path{}, integrity("path")
		}
	}
	cur := base
	canonical := []string{}
	for _, rel := range parts[:len(parts)-1] {
		var via metadata.Field
		found := false
		for _, f := range cur.Fields {
			if f.RelationshipName != nil && strings.EqualFold(*f.RelationshipName, rel) {
				via = f
				found = true
				break
			}
		}
		if !found || !via.Kind().Reference() || len(via.ReferenceTo) == 0 {
			return Path{}, integrity("path")
		}
		// The engine follows ReferenceTo[0]. Owner may only resolve to User.
		owner := strings.EqualFold(*via.RelationshipName, "Owner")
		if (len(via.ReferenceTo) != 1 && !owner) || (owner && !strings.EqualFold(via.ReferenceTo[0], "User")) {
			return Path{}, integrity("path")
		}
		target, e := snap.Object(via.ReferenceTo[0])
		if e != nil || !target.Queryable {
			return Path{}, integrity("path")
		}
		p.Hops = append(p.Hops, Hop{Object: cur, Field: via})
		canonical = append(canonical, *via.RelationshipName)
		cur = target
	}
	f, ok := listviews.Field(cur, parts[len(parts)-1])
	if !ok {
		return Path{}, integrity("path")
	}
	p.Field = f
	p.Object = cur
	p.SOQL = strings.Join(append(canonical, f.Name), ".")
	return p, nil
}
