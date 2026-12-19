package formula

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"slices"
	"strconv"
	"strings"
	"sync"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// Formula fields (Plan 61). The catalog keeps a formula field as a stored
// definition. Live adds the ones the engine accepts to their objects as
// read-only calculated fields, and gives the others the reason they stay
// stored. metadata.Load calls it through metadata.LiveFormulas.

func init() { metadata.LiveFormulas = Live }

// CodeFieldReturnType marks a formula field whose return type has no calculated
// form yet (Time, or a definition with no return type).
const CodeFieldReturnType = "unsupported-return-type"

// FieldDefinition is a formula field's stored definition, read from either
// form it is stored in: the JSON the schema commands and the Setup page
// write, or the CustomField XML a deploy keeps.
type FieldDefinition struct {
	// XML is the stored CustomField element, when the definition has one.
	XML                             string
	Name, Label, Source, ReturnType string
	Precision, Scale                int
	BlankAsZero                     bool
}

var returnKinds = map[string]fieldtype.Kind{
	"number": fieldtype.Number, "currency": fieldtype.Currency, "percent": fieldtype.Percent, "text": fieldtype.Text,
	"date": fieldtype.Date, "datetime": fieldtype.DateTime, "checkbox": fieldtype.Checkbox,
}

// ReturnKind is the field type of a formula's result.
func ReturnKind(returnType string) (fieldtype.Kind, bool) {
	k, ok := returnKinds[strings.ToLower(returnType)]
	return k, ok
}

// ParseFieldDefinition reads a stored formula definition.
func ParseFieldDefinition(raw []byte) (FieldDefinition, error) {
	var j struct {
		Name, Label, Formula, ReturnType, Blanks, XML string
		Precision, Scale                              *int
	}
	if err := json.Unmarshal(raw, &j); err != nil {
		return FieldDefinition{}, err
	}
	d := FieldDefinition{Name: j.Name, Label: j.Label, Source: j.Formula, ReturnType: j.ReturnType, BlankAsZero: !strings.EqualFold(j.Blanks, "BlankAsBlank")}
	if j.Precision != nil {
		d.Precision = *j.Precision
	}
	if j.Scale != nil {
		d.Scale = *j.Scale
	}
	if j.XML == "" {
		return d, nil
	}
	d.XML = j.XML
	var x struct {
		Label     string `xml:"label"`
		Formula   string `xml:"formula"`
		Type      string `xml:"type"`
		Precision string `xml:"precision"`
		Scale     string `xml:"scale"`
		Blanks    string `xml:"formulaTreatBlanksAs"`
	}
	if err := xml.Unmarshal([]byte(j.XML), &x); err != nil {
		return FieldDefinition{}, err
	}
	d.Source, d.ReturnType, d.BlankAsZero = x.Formula, x.Type, !strings.EqualFold(x.Blanks, "BlankAsBlank")
	d.Precision, _ = strconv.Atoi(x.Precision)
	d.Scale, _ = strconv.Atoi(x.Scale)
	if x.Label != "" {
		d.Label = x.Label
	}
	return d, nil
}

// Field is the calculated field a definition describes. ok is false when
// the return type has no calculated form.
func (d FieldDefinition) Field() (metadata.Field, bool) {
	k, ok := ReturnKind(d.ReturnType)
	if !ok {
		return metadata.Field{}, false
	}
	f := metadata.Field{Name: d.Name, Label: d.Label, Nillable: k != fieldtype.Checkbox, Options: metadata.Options{Kind: k}}
	switch {
	case k.Numeric():
		f.Precision, f.Scale = d.Precision, d.Scale
		if f.Precision == 0 {
			f.Precision = 18
		}
	case k == fieldtype.Text:
		f.Length = 1300
	}
	f = metadata.Complete(f)
	source := d.Source
	f.Calculated, f.CalculatedFormula = true, &source
	f.DefaultValue, f.DefaultedOnCreate = nil, false
	// A formula field can be filtered and sorted on, not grouped by (G61-03).
	f.Groupable = false
	f.Column = metadata.FormulaColumn(d.Name)
	f.Formula = &metadata.FormulaSpec{Source: d.Source, BlankAsZero: d.BlankAsZero}
	return f, true
}

// Options are the compile options of a formula field.
func FieldOptions(f metadata.Field) Options {
	typ := fieldTypes[f.Kind()]
	return Options{Type: typ, Scale: f.Scale, Blanks: blanksOf(f.Formula)}
}

// StoredSQL turns v, the SQL of formula field f's result, into the field's
// stored form: what a column of its type would hold and what queries show. A
// number is rounded to the field's scale, half away from zero; a percent is
// held as shown (0.25 is 25); a blank checkbox is false.
func StoredSQL(f metadata.Field, v string) string {
	switch k := f.Kind(); {
	case k == fieldtype.Percent:
		return "round(" + v + "*100," + strconv.Itoa(f.Scale) + ")"
	case k.Numeric():
		return "round(" + v + "," + strconv.Itoa(f.Scale) + ")"
	case k == fieldtype.Checkbox:
		return "COALESCE(" + v + ",false)"
	case k == fieldtype.Text:
		return "NULLIF(" + v + ",'')"
	}
	return v
}

func blanksOf(s *metadata.FormulaSpec) Blanks {
	if s != nil && !s.BlankAsZero {
		return BlankAsBlank
	}
	return BlankAsZero
}

// CheckField says whether the engine accepts a formula field definition on
// object, against a catalog that may already hold it. The first problem is
// the reason it is not calculated.
func CheckField(snap *metadata.Snapshot, object string, d FieldDefinition) []Problem {
	f, ok := d.Field()
	if !ok {
		return []Problem{returnTypeProblem(d.ReturnType)}
	}
	trial := withField(snap, object, f)
	_, problems := Compile(trial, object, d.Source, FieldOptions(f))
	return problems
}

func returnTypeProblem(t string) Problem {
	if t == "" {
		return Problem{Code: CodeFieldReturnType, Message: "The formula field has no return type.", Pos: Pos{1, 1}}
	}
	return Problem{Code: CodeFieldReturnType, Message: "Formula return type " + t + " is not supported yet", Pos: Pos{1, 1}}
}

// withField returns a copy of snap in which object carries f, replacing a
// field of the same name.
func withField(snap *metadata.Snapshot, object string, f metadata.Field) *metadata.Snapshot {
	out := *snap
	out.Objects = slices.Clone(snap.Objects)
	for i := range out.Objects {
		o := &out.Objects[i]
		if !strings.EqualFold(o.Name, object) {
			continue
		}
		o.Fields = slices.DeleteFunc(slices.Clone(o.Fields), func(x metadata.Field) bool { return strings.EqualFold(x.Name, f.Name) })
		o.Fields = append(o.Fields, f)
	}
	return &out
}

// withoutField returns a copy of snap in which object's live formula field
// name is only a stored definition.
func withoutField(snap *metadata.Snapshot, object, name string) *metadata.Snapshot {
	out := *snap
	out.Objects = slices.Clone(snap.Objects)
	for i := range out.Objects {
		o := &out.Objects[i]
		if strings.EqualFold(o.Name, object) {
			o.Fields = slices.DeleteFunc(slices.Clone(o.Fields), func(x metadata.Field) bool { return x.Formula != nil && strings.EqualFold(x.Name, name) })
		}
	}
	return &out
}

type liveResult struct {
	live   bool
	reason string
	object int
	field  metadata.Field
}

// liveCache keeps the outcome of Live for each tenant's latest catalog, so
// a catalog that is loaded for every request compiles its formulas once.
// An entry is used only when its key matches: a SHA-256 over the tenant and
// everything a formula's outcome depends on, so one tenant can't craft a
// catalog that reads another's entry. The catalog revision is not the key,
// because a transaction that changes the schema loads the catalog again
// before it raises the revision. One entry per tenant means a full cache
// drops one tenant's entry, never everyone's.
type liveEntry struct {
	key      [sha256.Size]byte
	results  []liveResult
	defaults []defaultResult
}

const liveCacheTenants = 4096

var liveCache = struct {
	sync.Mutex
	entries map[string]liveEntry
}{entries: map[string]liveEntry{}}

func liveKey(snap *metadata.Snapshot) [sha256.Size]byte {
	h := sha256.New()
	w := func(parts ...string) {
		for _, p := range parts {
			// Length-prefixed, so no two part lists share an encoding.
			h.Write([]byte(strconv.Itoa(len(p)) + ":" + p))
		}
	}
	w(snap.Tenant, strconv.FormatBool(snap.MultiCurrency))
	for _, o := range snap.Objects {
		w("o", o.Name, o.Schema, o.Table)
		for _, f := range o.Fields {
			rel := ""
			if f.RelationshipName != nil {
				rel = *f.RelationshipName
			}
			def := ""
			if f.DefaultValueFormula != nil {
				def = "=" + *f.DefaultValueFormula
			}
			w(f.Name, string(f.Kind()), f.Type, f.Column, rel, strconv.Itoa(f.Scale), strconv.Itoa(f.Precision), strconv.Itoa(len(f.ReferenceTo)), strings.Join(f.ReferenceTo, ","), def)
		}
	}
	for _, sf := range snap.Stored {
		w("s", sf.Object, sf.Name, sf.Kind, string(sf.Definition))
	}
	return [sha256.Size]byte(h.Sum(nil))
}

// Live adds every accepted formula definition in snap.Stored to its object.
// A formula can read another formula field, so a rejected one can take
// others with it: the pass repeats until nothing changes. The formulas of
// one object share its limit of 15 relationships (docs/compat D60-08). Live
// also gives each default-value formula its DefaultReason (defaults.go).
func Live(snap *metadata.Snapshot) {
	if !slices.ContainsFunc(snap.Stored, func(sf metadata.StoredField) bool { return sf.Kind == string(fieldtype.Formula) }) && !hasDefaults(snap) {
		return
	}
	// A second pass over a catalog that already carries its formula fields
	// starts from the stored definitions again.
	for i := range snap.Objects {
		if slices.ContainsFunc(snap.Objects[i].Fields, func(f metadata.Field) bool { return f.Formula != nil }) {
			snap.Objects[i].Fields = slices.DeleteFunc(slices.Clone(snap.Objects[i].Fields), func(f metadata.Field) bool { return f.Formula != nil })
		}
	}
	key := liveKey(snap)
	liveCache.Lock()
	entry, ok := liveCache.entries[snap.Tenant]
	liveCache.Unlock()
	if cached := entry.results; ok && entry.key == key && len(cached) == len(snap.Stored) {
		cloned := map[int]bool{}
		for i, r := range cached {
			snap.Stored[i].Live, snap.Stored[i].Reason = r.live, r.reason
			if !r.live {
				continue
			}
			if !cloned[r.object] {
				cloned[r.object] = true
				snap.Objects[r.object].Fields = slices.Clone(snap.Objects[r.object].Fields)
			}
			snap.Objects[r.object].Fields = append(snap.Objects[r.object].Fields, r.field)
		}
		restoreDefaults(snap, entry.defaults, cloned)
		return
	}
	compileLive(snap)
	defaults := compileDefaults(snap)
	results := make([]liveResult, len(snap.Stored))
	for i, sf := range snap.Stored {
		results[i] = liveResult{live: sf.Live, reason: sf.Reason}
		if !sf.Live {
			continue
		}
		results[i].object = slices.IndexFunc(snap.Objects, func(o metadata.Object) bool { return o.Name == sf.Object })
		results[i].field, _ = snap.Field(sf.Object, sf.Name)
	}
	liveCache.Lock()
	if _, known := liveCache.entries[snap.Tenant]; !known && len(liveCache.entries) >= liveCacheTenants {
		for tenant := range liveCache.entries { // make room: drop one other tenant
			delete(liveCache.entries, tenant)
			break
		}
	}
	liveCache.entries[snap.Tenant] = liveEntry{key, results, defaults}
	liveCache.Unlock()
}

func compileLive(snap *metadata.Snapshot) {
	type candidate struct {
		stored int
		object int
		field  metadata.Field
	}
	var live []candidate
	for i := range snap.Stored {
		sf := &snap.Stored[i]
		sf.Live, sf.Reason = false, ""
		if sf.Kind != string(fieldtype.Formula) {
			continue
		}
		object := slices.IndexFunc(snap.Objects, func(o metadata.Object) bool { return o.Name == sf.Object })
		d, err := ParseFieldDefinition(sf.Definition)
		if err != nil || object < 0 {
			sf.Reason = "The stored definition can't be read."
			continue
		}
		d.Name = sf.Name
		f, ok := d.Field()
		if !ok {
			sf.Reason = returnTypeProblem(d.ReturnType).Message
			continue
		}
		if slices.ContainsFunc(snap.Objects[object].Fields, func(x metadata.Field) bool { return strings.EqualFold(x.Name, f.Name) }) {
			sf.Reason = "A field with this name already exists."
			continue
		}
		live = append(live, candidate{i, object, f})
	}
	if len(live) == 0 {
		return
	}
	// The loaded objects share their field slices with nothing else yet, but
	// append could still write into spare capacity a caller kept: clone.
	touched := map[int]bool{}
	for _, c := range live {
		if !touched[c.object] {
			touched[c.object] = true
			snap.Objects[c.object].Fields = slices.Clone(snap.Objects[c.object].Fields)
		}
		snap.Objects[c.object].Fields = append(snap.Objects[c.object].Fields, c.field)
	}
	drop := func(c candidate, reason string) {
		snap.Stored[c.stored].Reason = reason
		o := &snap.Objects[c.object]
		o.Fields = slices.DeleteFunc(o.Fields, func(x metadata.Field) bool { return x.Formula != nil && x.Name == c.field.Name })
	}
	for changed := true; changed; {
		changed = false
		spans := map[int]map[string]bool{}
		kept := live[:0]
		for _, c := range live {
			checked, problems := Compile(snap, snap.Objects[c.object].Name, c.field.Formula.Source, FieldOptions(c.field))
			if len(problems) > 0 {
				drop(c, problems[0].Message)
				changed = true
				continue
			}
			if spans[c.object] == nil {
				spans[c.object] = map[string]bool{}
			}
			added := 0
			for _, s := range checked.Spans {
				if !spans[c.object][strings.ToLower(s)] {
					added++
				}
			}
			if len(spans[c.object])+added > 15 {
				drop(c, "The formula references fields across 16 unique relationships while only 15 are allowed. Please contact support at salesforce.com for more assistance.")
				changed = true
				continue
			}
			for _, s := range checked.Spans {
				spans[c.object][strings.ToLower(s)] = true
			}
			kept = append(kept, c)
		}
		live = kept
	}
	for _, c := range live {
		snap.Stored[c.stored].Live = true
	}
}
