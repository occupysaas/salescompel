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

// exportTestable reports whether a rule can be judged from the export alone.
// Prior values don't exist in an export, and parent reads would follow
// source-org IDs that never exist in the target, so both are untestable.
// A global reads the running user or the organization, which an export has
// no counterpart for, so a rule that reads one is untestable too.
func exportTestable(c *formula.Checked) bool {
	if len(c.Prior) > 0 || c.ReadsUser {
		return false
	}
	for _, read := range c.Reads {
		if len(read.Path) > 0 {
			return false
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
		unsupported := func(message string) {
			it.Classification, it.Severity, it.Code, it.Message = Unsupported, Blocker, "validation-rule-unsupported", message
			// A deploy-invalid item's position points at the deploy message.
			it.Line, it.Column = nil, nil
		}
		if _, err := snap.Object(r.Object); err != nil {
			unsupported("Object " + r.Object + " does not exist in SalesCompel, so the rule can't be enforced.")
			continue
		}
		c, problems := validation.Check(snap, r)
		if len(problems) > 0 {
			unsupported(Codes["validation-rule-unsupported"] + " " + problems[0].Message)
			continue
		}
		if it.Classification == Invalid {
			continue
		}
		it.Code, it.Classification, it.Severity, it.Message = "", Supported, Info, "The validation rule is supported."
		if !exportTestable(c) {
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

// evaluate reads the CSV once. Each rule gets its own batches, so a cell a
// rule does not read never keeps a row from that rule.
func (g *ruleBatch) evaluate(ctx context.Context, q formula.Querier, snap *metadata.Snapshot, file *bundle.ObjectFile, env formula.Env) error {
	header, _ := file.Header()
	if len(header) == 0 {
		return nil
	}
	fields := make([]metadata.Field, len(header))
	rules := make([]*valueRule, len(header))
	for i, h := range header {
		fields[i], _ = snap.Field(file.Name, h)
		rules[i] = catalogRule(fields[i])
	}
	// columns[j] lists the header columns rule j reads (root fields only).
	columns := make([][]int, len(g.checks))
	idColumn := -1
	for i, f := range fields {
		if f.Name == "" {
			continue
		}
		if strings.EqualFold(f.Name, "Id") && idColumn < 0 {
			idColumn = i
		}
		for j, c := range g.checks {
			if slices.ContainsFunc(c.Reads, func(r formula.FieldRef) bool { return strings.EqualFold(r.Field.Name, f.Name) }) {
				columns[j] = append(columns[j], i)
			}
		}
	}
	rows := make([][]formula.WriteRow, len(g.checks))
	ids := make([][]string, len(g.checks))
	flush := func(j int) error {
		if len(rows[j]) == 0 {
			return nil
		}
		results, err := formula.EvalAll(ctx, q, snap, g.checks[j:j+1], file.Name, env, rows[j])
		if err != nil {
			return err
		}
		it := g.items[j]
		for i, row := range results {
			if res := row[0]; !res.Err && res.Value != true {
				continue
			}
			if it.Rows == nil {
				it.Rows = new(int)
				it.Classification, it.Severity, it.Code = Supported, Warning, "validation-rule-rejects-rows"
				it.Message = Codes[it.Code]
			}
			*it.Rows++
			if id := ids[j][i]; id != "" && len(it.ExampleIDs) < 5 {
				it.ExampleIDs = append(it.ExampleIDs, id)
			}
		}
		rows[j], ids[j] = rows[j][:0], ids[j][:0]
		return nil
	}
	_, err := file.Rows(func(_ int, record []string) error {
		id := ""
		if idColumn >= 0 && idColumn < len(record) {
			id = record[idColumn]
		}
	rule:
		for j := range g.checks {
			values := map[string]any{}
			for _, i := range columns[j] {
				if i >= len(record) {
					continue
				}
				value, ok := ruleCell(fields[i], rules[i], record[i])
				if !ok {
					g.items[j].NotEvaluated++
					continue rule
				}
				values[fields[i].Name] = value
			}
			rows[j] = append(rows[j], formula.WriteRow{New: values, IsNew: true})
			ids[j] = append(ids[j], id)
			if len(rows[j]) == 500 {
				if err := flush(j); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for j := range g.checks {
		if err := flush(j); err != nil {
			return err
		}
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
