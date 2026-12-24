package dryrun

import (
	"fmt"
	"slices"
	"strings"

	"salescompel/internal/bundle"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// Target merges the tenant catalog with what the metadata would add.
type Target struct {
	Catalog metadata.Snapshot
	Meta    MetadataView
}

var systemFields = []string{"Id", "CreatedDate", "CreatedById", "LastModifiedDate", "LastModifiedById",
	"SystemModstamp", "IsDeleted", "LastViewedDate", "LastReferencedDate", "OwnerId"}

const (
	maxLines      = 5
	fileShaColumn = "SalesCompelFileSha256"
)

func isSystemField(name string) bool {
	return slices.ContainsFunc(systemFields, func(s string) bool { return strings.EqualFold(s, name) })
}

// ClassifyData classifies every object file, its columns and its values, and
// the bundle's inaccessible list. It streams rows and never keeps them.
func ClassifyData(in *bundle.Input, t Target, metadataGiven bool) []Item {
	var items []Item
	names := make([]string, 0, len(in.Objects))
	for n := range in.Objects {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		items = append(items, classifyObject(in, t, in.Objects[n], metadataGiven)...)
	}
	if in.Manifest != nil {
		for _, e := range in.Manifest.Inaccessible {
			items = append(items, inaccessibleItem(e))
		}
	}
	return items
}

// column is one CSV column resolved against the target.
type column struct {
	name string
	rule *valueRule
	stat *valueStat
}

type valueStat struct {
	rejected, unlisted         int
	rejectedLines, unlistedLns []int
}

func classifyObject(in *bundle.Input, t Target, o *bundle.ObjectFile, metadataGiven bool) []Item {
	path := ""
	if len(o.Parts) > 0 {
		path = o.Parts[0].Path
	}
	obj, inCatalog := catalogObject(t.Catalog, o.Name)
	key := strings.ToLower(o.Name)
	metaFields, inMeta := t.Meta.Objects[key]
	inMeta = inMeta && !t.Meta.StoredObjects[key]
	name := o.Name
	if inCatalog {
		name = obj.Name
	}
	if inCatalog && (obj.Name == "ForecastingItem" || obj.Name == "Period") {
		// Plan 81: forecast items and periods are calculated from the
		// opportunities and the calendar; the load skips their files.
		rows, problems := countRows(o)
		it := Item{Area: "data", Type: "Object", Name: name, Path: path, Classification: Supported, Severity: Info, Code: "object-calculated", Message: Codes["object-calculated"], Rows: &rows}
		return append([]Item{it}, ProblemItems(problems)...)
	}
	header, _ := o.Header()
	if !inCatalog && !inMeta {
		rows, problems := countRows(o)
		it := Item{Area: "data", Type: "Object", Name: name, Path: path, Classification: Absent, Severity: Blocker, Code: "object-absent", Rows: &rows}
		if ns := packageOf(o.Name); ns != "" && t.Meta.Package[ns] {
			it.Classification, it.Severity, it.Code = Unsupported, Info, "package-object"
		}
		if rows == 0 && it.Code == "object-absent" {
			it.Severity, it.Code = Info, "object-absent-empty"
		}
		it.Message = Codes[it.Code]
		return append([]Item{it}, ProblemItems(problems)...)
	}

	var items []Item
	field := func(col, code, msg string, class Class, sev Severity) {
		items = append(items, Item{Area: "data", Type: "Field", Name: name + "." + col, Path: path, Classification: class, Severity: sev, Code: code, Message: msg})
	}
	personIndex := -1
	cols := make([]column, len(header))
	inHeader := map[string]bool{}
	for i, h := range header {
		cols[i].name = h
		lower := strings.ToLower(h)
		inHeader[lower] = true
		if key == "account" && lower == "ispersonaccount" {
			personIndex = i
		}
		if !t.Catalog.PersonAccounts && personColumn(key, lower) {
			continue
		}
		code, class, sev, rule := resolveColumn(in, t, obj, inCatalog, metaFields, name, h)
		cols[i].rule = rule
		if code != "" {
			field(h, code, Codes[code], class, sev)
		}
		if rule != nil {
			cols[i].stat = &valueStat{}
		}
	}
	if !inHeader["id"] {
		field("Id", "id-column-missing", Codes["id-column-missing"], Supported, Warning)
	}
	if metadataGiven {
		keys := make([]string, 0, len(metaFields))
		for k := range metaFields {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if !inHeader[k] {
				field(metaFields[k].displayName(k), "field-not-exported", Codes["field-not-exported"], Inaccessible, Warning)
			}
		}
	}

	rows, people := 0, 0
	problems, _ := o.Rows(func(n int, rec []string) error {
		rows = n
		if personIndex >= 0 && personIndex < len(rec) {
			v := strings.TrimSpace(rec[personIndex])
			if v == "1" || strings.EqualFold(v, "true") {
				people++
			}
		}
		for i := range cols {
			s := cols[i].stat
			if s == nil || i >= len(rec) {
				continue
			}
			switch cols[i].rule.check(rec[i]) {
			case valueRejected:
				s.rejected++
				if len(s.rejectedLines) < maxLines {
					s.rejectedLines = append(s.rejectedLines, n)
				}
			case valueUnlisted:
				s.unlisted++
				if len(s.unlistedLns) < maxLines {
					s.unlistedLns = append(s.unlistedLns, n)
				}
			}
		}
		return nil
	})
	items = append([]Item{{Area: "data", Type: "Object", Name: name, Path: path, Classification: Supported, Severity: Info, Rows: &rows,
		Message: "The object and its columns can be loaded."}}, items...)
	if len(problems) > 0 {
		// A file that cannot be read in full makes the input invalid; its
		// values are not judged.
		return append(items, ProblemItems(problems)...)
	}
	if people > 0 {
		it := Item{Area: "data", Type: "PersonAccount", Name: name, Path: path, Rows: &people, Classification: Supported, Severity: Info, Message: "These Account rows are person accounts."}
		if !t.Catalog.PersonAccounts {
			it.Classification, it.Severity, it.Code = Absent, Blocker, "person-accounts-disabled"
			it.Message = Codes[it.Code]
			if tenant := t.Catalog.Tenant; tenant != "" {
				it.Message = strings.Replace(it.Message, "<tenant>", tenant, 1)
			}
		}
		items = append(items, it)
	}
	for _, c := range cols {
		if c.stat == nil {
			continue
		}
		if c.stat.rejected > 0 {
			items = append(items, Item{Area: "data", Type: "Field", Name: name + "." + c.name, Path: path, Classification: Absent, Severity: Blocker,
				Code: "value-rejected", Message: fmt.Sprintf("%d values can't be stored in this field.", c.stat.rejected), Lines: c.stat.rejectedLines})
		}
		if c.stat.unlisted > 0 {
			items = append(items, Item{Area: "data", Type: "Field", Name: name + "." + c.name, Path: path, Classification: Supported, Severity: Info,
				Code: "value-unlisted", Message: fmt.Sprintf("%d values are not in this field's picklist.", c.stat.unlisted), Lines: c.stat.unlistedLns})
		}
	}
	return items
}

// When disabled, report the feature once instead of each missing mirror.
func personColumn(object, field string) bool {
	switch object {
	case "contact":
		return field == "ispersonaccount"
	case "recordtype":
		return field == "ispersontype"
	case "account":
		switch field {
		case "ispersonaccount", "firstname", "lastname", "salutation":
			return true
		}
		return strings.HasSuffix(field, "__pc") || (strings.HasPrefix(field, "person") && !strings.Contains(field, "__"))
	}
	return false
}

func countRows(o *bundle.ObjectFile) (int, []bundle.Problem) {
	rows := 0
	problems, _ := o.Rows(func(n int, _ []string) error { rows = n; return nil })
	return rows, problems
}

func catalogObject(s metadata.Snapshot, name string) (metadata.Object, bool) {
	for _, o := range s.Objects {
		if strings.EqualFold(o.Name, name) {
			return o, true
		}
	}
	return metadata.Object{}, false
}

// resolveColumn returns the item to report for a column (empty code means a
// plain supported column) and the value rule to apply to its cells.
func resolveColumn(in *bundle.Input, t Target, obj metadata.Object, inCatalog bool, meta FieldSet, name, col string) (code string, class Class, sev Severity, rule *valueRule) {
	lower := strings.ToLower(col)
	var cf *metadata.Field
	if inCatalog {
		for i := range obj.Fields {
			if strings.EqualFold(obj.Fields[i].Name, col) {
				cf = &obj.Fields[i]
				rule = catalogRule(*cf)
				break
			}
		}
	}
	def, inMeta := meta[lower]
	if inMeta {
		rule = rule.overlay(def)
	}
	switch {
	case in.Kind == bundle.KindBundle && strings.EqualFold(col, fileShaColumn):
		return "", "", "", nil
	case isSystemField(col):
		return "system-field", Supported, Info, rule
	case inMeta && t.Meta.Computed[strings.ToLower(name+"."+col)]:
		if slices.Contains([]string{"Location", "Html", "EncryptedText"}, def.Type) {
			return "field-type-stored", StoredNotEnforced, Info, nil
		}
		return "computed-value-dropped", StoredNotEnforced, Info, nil
	case cf != nil && (cf.Calculated || cf.Kind().Stored()):
		if cf.Calculated || cf.Kind() == fieldtype.Formula || cf.Kind() == fieldtype.RollupSummary {
			return "computed-value-dropped", StoredNotEnforced, Info, nil
		}
		return "field-type-stored", StoredNotEnforced, Info, nil
	case cf != nil || inMeta:
		return "", "", "", rule
	case storedInCatalog(t.Catalog, name, col):
		return "field-type-stored", StoredNotEnforced, Info, nil
	}
	if ns := packageOf(col); ns != "" && t.Meta.Package[ns] {
		return "package-column", Unsupported, Info, nil
	}
	return "field-absent", Absent, Blocker, nil
}

func storedInCatalog(s metadata.Snapshot, object, field string) bool {
	return slices.ContainsFunc(s.Stored, func(f metadata.StoredField) bool {
		return strings.EqualFold(f.Object, object) && strings.EqualFold(f.Name, field)
	})
}

// packageOf returns the namespace prefix of a custom column name, or "".
func packageOf(col string) string { return segmentNamespace(col) }

func (d FieldDef) displayName(fallback string) string {
	if d.Name != "" {
		return d.Name
	}
	return fallback
}

// inaccessibleItem maps one manifest entry to a report item. Entries without
// an area are data fields or objects, as in bundles from older extractors.
func inaccessibleItem(e bundle.InaccessibleEntry) Item {
	msg := Codes["extractor-inaccessible"]
	if e.Reason != "" {
		msg += " " + e.Reason
	}
	it := Item{Area: "data", Classification: Inaccessible, Severity: Warning, Code: "extractor-inaccessible", Message: msg}
	switch e.Area {
	case "metadata":
		it.Area, it.Type, it.Name = "metadata", e.Type, e.Name
		if it.Type == "" {
			it.Type = "Metadata"
		}
	case "files":
		it.Area, it.Type, it.Name = "files", e.Object, e.Name
		if it.Type == "" {
			it.Type = e.Type
		}
		if e.Count > 0 {
			n := e.Count
			it.Rows = &n
		}
	default:
		// No area: a legacy entry, always shown as a field.
		it.Type, it.Name = "Field", e.Object
		if e.Field != "" {
			it.Name = e.Object + "." + e.Field
		}
		if e.Area == "data" && e.Field == "" {
			it.Type = "Object"
		}
	}
	return it
}
