package reports

import (
	"sort"

	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

type FieldOption struct {
	Path         string   `json:"path"`
	Label        string   `json:"label"`
	Type         string   `json:"type"`
	Groupable    bool     `json:"groupable"`
	Aggregatable []string `json:"aggregatable"`
	Children     bool     `json:"children"`
}

// Fields enumerates only readable scalar paths and traversable relationships.
// ResolvePath enforces the engine's polymorphic and two-hop restrictions.
// Setup objects and the flow views are not reportable.
// spec: rpt-02, rpt-03, rpt-05
func Fields(snap metadata.Snapshot, p policy.Principal, object string) ([]FieldOption, error) {
	base, e := snap.Object(object)
	if e != nil || !base.Queryable || metadata.IsSetupObject(base.Name) || base.Schema == metadata.SetupSchema || metadata.IsFlowView(base.Name) || !p.Perms.Object(base.Name).Read {
		return nil, contract.Problem(404, "NOT_FOUND", "Object not found")
	}
	out := []FieldOption{}
	var walk func(metadata.Object, string, int)
	walk = func(o metadata.Object, prefix string, depth int) {
		for _, f := range o.Fields {
			raw := prefix + f.Name
			path, e := ResolvePath(snap, base, raw)
			if e != nil || !readable(path, p.Perms) || f.Kind() == fieldtype.Address || f.Kind() == fieldtype.Geolocation {
				continue
			}
			funcs := []string{}
			for _, fn := range []string{"SUM", "AVG", "MIN", "MAX"} {
				if validMeasure(fn, f.Kind()) {
					funcs = append(funcs, fn)
				}
			}
			index := len(out)
			out = append(out, FieldOption{Path: raw, Label: f.Label, Type: f.Type, Groupable: f.Groupable || f.Kind() == fieldtype.Date || f.Kind() == fieldtype.DateTime, Aggregatable: funcs})
			if depth < 2 && f.RelationshipName != nil {
				target, e := ResolvePath(snap, base, prefix+*f.RelationshipName+".Id")
				if e == nil && readable(target, p.Perms) {
					before := len(out)
					walk(target.Object, prefix+*f.RelationshipName+".", depth+1)
					out[index].Children = len(out) > before
				}
			}
		}
	}
	walk(base, "", 0)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
