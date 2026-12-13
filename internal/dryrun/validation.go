package dryrun

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"salescompel/internal/bundle"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
)

// ruleSnapshot includes transient columns for fields created by the import.
func (t Target) ruleSnapshot() metadata.Snapshot {
	snap := t.Catalog
	snap.Objects = slices.Clone(snap.Objects)
	for name, defs := range t.Meta.Objects {
		i := slices.IndexFunc(snap.Objects, func(o metadata.Object) bool { return strings.EqualFold(name, o.Name) })
		if i < 0 {
			if t.Meta.StoredObjects[name] {
				continue
			}
			i = len(snap.Objects)
			snap.Objects = append(snap.Objects, metadata.Object{Name: name, Fields: []metadata.Field{{Name: "Id", Column: "id", Options: metadata.Options{Kind: fieldtype.Id}}}})
		}
		o := &snap.Objects[i]
		o.Fields = slices.Clone(o.Fields)
		for _, d := range defs {
			if d.Stored {
				continue
			}
			j := slices.IndexFunc(o.Fields, func(f metadata.Field) bool { return strings.EqualFold(f.Name, d.Name) })
			kind := fieldtype.Kind(d.Type)
			if kind == "URL" {
				kind = fieldtype.Url
			}
			if !kind.Active() {
				continue
			}
			f := metadata.Field{Name: d.Name, Column: d.Name, Length: d.Length, Scale: d.Scale, Precision: d.Precision, Options: metadata.Options{Kind: kind}}
			if j >= 0 {
				f = o.Fields[j]
				f.Options.Kind = kind
				if d.Precision > 0 {
					f.Precision, f.Scale = d.Precision, d.Scale
				}
				if d.Length > 0 {
					f.Length = d.Length
				}
			}
			if d.ReferenceTo != "" && j < 0 {
				rel := strings.TrimSuffix(d.Name, "__c") + "__r"
				f.RelationshipName = &rel
				f.ReferenceTo = []string{d.ReferenceTo}
			}
			if j >= 0 {
				o.Fields[j] = f
			} else {
				o.Fields = append(o.Fields, f)
			}
		}
	}
	return snap
}

// Parent columns come from tenant tables. Only the root row can supply a new field.
func parentsAvailable(c *formula.Checked, catalog metadata.Snapshot) bool {
	for _, read := range c.Reads {
		owner := ""
		for _, hop := range read.Path {
			if owner != "" {
				if _, err := catalog.Field(owner, hop.Name); err != nil {
					return false
				}
			}
			owner = hop.ReferenceTo[0]
		}
		if owner != "" {
			if _, err := catalog.Field(owner, read.Field.Name); err != nil {
				return false
			}
		}
	}
	return true
}

type ruleBatch struct {
	checks []*formula.Checked
	items  []*Item
}

func (t Target) compileRules(snap *metadata.Snapshot) map[string]*ruleBatch {
	groups := map[string]*ruleBatch{}
	for i, r := range t.Meta.rules {
		it := &t.Meta.Items[i]
		c, problems := validation.Check(snap, r)
		if len(problems) > 0 {
			it.Classification, it.Severity, it.Code = Unsupported, Blocker, "validation-rule-unsupported"
			it.Message = Codes[it.Code] + " " + problems[0].Message
			continue
		}
		if it.Classification == Invalid {
			continue
		}
		it.Code, it.Classification, it.Severity, it.Message = "", Supported, Info, "The validation rule is supported."
		if len(c.Prior) > 0 || !parentsAvailable(c, t.Catalog) {
			it.Message = "This rule can't be tested against the export."
			continue
		}
		key := strings.ToLower(r.Object)
		g := groups[key]
		if g == nil {
			g = &ruleBatch{}
			groups[key] = g
		}
		g.checks = append(g.checks, c)
		g.items = append(g.items, it)
	}
	return groups
}

// EvaluateRules classifies each active rule and scans each relevant object's CSV once.
func (t Target) EvaluateRules(ctx context.Context, q formula.Querier, in *bundle.Input, now time.Time) error {
	if len(t.Meta.rules) == 0 {
		return nil
	}
	snap := t.ruleSnapshot()
	groups := t.compileRules(&snap)
	if now.IsZero() {
		now = time.Now()
	}
	for name, file := range in.Objects {
		if g := groups[strings.ToLower(name)]; g != nil {
			if err := g.evaluate(ctx, q, &snap, file, formula.Env{Now: now}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *ruleBatch) evaluate(ctx context.Context, q formula.Querier, snap *metadata.Snapshot, file *bundle.ObjectFile, env formula.Env) error {
	header, _ := file.Header()
	fields := make([]metadata.Field, len(header))
	rules := make([]*valueRule, len(header))
	for i, h := range header {
		fields[i], _ = snap.Field(file.Name, h)
		rules[i] = catalogRule(fields[i])
	}
	if len(header) == 0 {
		return nil
	}
	var rows []formula.WriteRow
	var ids []string
	flush := func() error {
		results, err := formula.EvalAll(ctx, q, snap, g.checks, file.Name, env, rows)
		if err != nil {
			return err
		}
		for i, row := range results {
			for j, res := range row {
				it := g.items[j]
				if !res.Err && res.Value != true {
					continue
				}
				if it.Rows == nil {
					it.Rows = new(int)
					it.Classification, it.Severity, it.Code = Supported, Warning, "validation-rule-rejects-rows"
					it.Message = Codes[it.Code]
				}
				*it.Rows++
				if ids[i] != "" && len(it.ExampleIDs) < 5 {
					it.ExampleIDs = append(it.ExampleIDs, ids[i])
				}
			}
		}
		rows = rows[:0]
		ids = ids[:0]
		return nil
	}
	_, err := file.Rows(func(_ int, record []string) error {
		values := map[string]any{}
		id := ""
		for i, s := range record {
			f := fields[i]
			if f.Name == "" {
				continue
			}
			value, ok := ruleCell(f, rules[i], s)
			if !ok {
				for _, it := range g.items {
					it.NotEvaluated++
				}
				return nil
			}
			values[f.Name] = value
			if strings.EqualFold(f.Name, "Id") {
				id = s
			}
		}
		rows = append(rows, formula.WriteRow{New: values, IsNew: true})
		ids = append(ids, id)
		if len(rows) == 500 {
			return flush()
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(rows) > 0 {
		return flush()
	}
	return nil
}

// ruleCell converts a CSV cell to the value EvalAll expects for the field.
// ok is false for a value the field cannot take; the row is then not evaluated.
func ruleCell(f metadata.Field, r *valueRule, s string) (any, bool) {
	if s == "" {
		return nil, true
	}
	if !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 || (r != nil && r.check(s) == valueRejected) {
		return nil, false
	}
	switch {
	case f.Kind().Numeric():
		p, scale := f.NumericBounds()
		val, err := fieldtype.Decimal(s, p, scale)
		return val, err == nil
	case f.Kind() == fieldtype.DateTime:
		dt, err := fieldtype.ParseDateTime(s)
		return dt.UTC().Format(time.RFC3339), err == nil
	case f.Kind() == fieldtype.Checkbox:
		return strings.EqualFold(s, "true") || s == "1", true
	}
	return s, true
}
