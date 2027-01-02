package dryrun

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/validation"
)

// FieldSet holds an object's fields. The key is the lower-case field name.
type FieldSet map[string]FieldDef

// FieldDef is what a data check needs to know about a field. Values lists
// every picklist value the metadata names and Inactive the ones among them
// marked inactive.
type FieldDef struct {
	ReferenceTo              string
	Name                     string // API name as written in the metadata
	Type                     string
	Length, Precision, Scale int
	Values, Inactive         []string
	Restricted, Stored       bool
}

// MetadataView is the classified metadata and what it adds to the target schema.
type MetadataView struct {
	rules    map[int]validation.Rule // active rules by index in Items, for EvaluateRules
	Items    []Item
	Objects  map[string]FieldSet // objects the metadata would create or that exist only as stored; key lower-case
	Computed map[string]bool     // "object.field" lower-case: formula, Summary, other stored types
	Package  map[string]bool     // namespaces seen
	// StoredObjects are objects in Objects that the metadata does not create:
	// stored whole or known only through children. Key lower-case.
	StoredObjects map[string]bool
}

const appliedMessage = "Applied by the metadata deploy."

// childElements maps the elements an object file keeps as children to their
// metadata types.
var childElements = map[string]string{
	"validationRules": "ValidationRule", "listViews": "ListView", "compactLayouts": "CompactLayout",
	"webLinks": "WebLink", "fieldSets": "FieldSet", "businessProcesses": "BusinessProcess",
	"sharingReasons": "SharingReason",
}

// ClassifyMetadata classifies the components Check reported and the source
// code components SplitCode took out of the ZIP.
func ClassifyMetadata(r metadeploy.CheckResult, code []mdapi.Component, namespace string, hasData func(object string) bool) MetadataView {
	return ClassifyMetadataIn(nil, r, code, namespace, hasData)
}

// accessDropped introduces a principal access entry the deploy drops while
// the rest of its permission set or profile applies (D104-08).
const accessDropped = "The deploy drops this principal access entry, because its External Credential is not here; the rest of the component applies."

// ClassifyMetadataIn is ClassifyMetadata with the target catalog, so an
// active flow is compiled against it. A nil catalog defers catalog lookups.
func ClassifyMetadataIn(snap *metadata.Snapshot, r metadeploy.CheckResult, code []mdapi.Component, namespace string, hasData func(object string) bool) MetadataView {
	v := MetadataView{rules: map[int]validation.Rule{}, Objects: map[string]FieldSet{}, Computed: map[string]bool{}, Package: map[string]bool{}, StoredObjects: map[string]bool{}}
	if r.ErrorMessage != "" {
		v.add(Item{Area: "metadata", Classification: Invalid, Severity: Blocker, Code: "metadata-invalid", Message: r.ErrorMessage})
		return v
	}
	all := slices.Clone(r.Components)
	for _, c := range code {
		all = append(all, codeChecked(c))
	}
	seen := map[string]bool{}
	for _, c := range all {
		seen[c.Component.Type+"/"+c.Component.FullName] = true
	}
	archiveCalls := sync.OnceValue(func() callTargets { return flowTargets(snap, r) })
	createdObjects := map[string]bool{}
	packages := map[string]int{}
	var order []string
	for _, c := range all {
		cp := c.Component
		if v.externalService(c) {
			continue
		}
		if c.Outcome == metadeploy.OutcomeFailed {
			v.failed(c)
			// An active rule that Check refused still goes to the engine, so
			// the item can name the formula problem.
			if cp.Type == "ValidationRule" && cp.Node != nil && cp.Node.Value("active") == "true" {
				v.recordRule(len(v.Items)-1, cp)
			}
			continue
		}
		if ns := namespaceOf(cp); ns != "" && !strings.EqualFold(ns, namespace) {
			if packages[ns] == 0 {
				order = append(order, ns)
			}
			packages[ns]++
			v.Package[ns] = true
			continue
		}
		v.collect(c)
		if cp.Type == "CustomObject" && c.Outcome == metadeploy.OutcomeApplied {
			createdObjects[strings.ToLower(cp.FullName)] = true
		}
		if v.flowRuns(snap, c, r.Files, archiveCalls) {
			continue
		}
		v.outboundMessages(c)
		if cp.Type == "Workflow" && v.workflowRules(c, r.Files[cp.FileName], r.Catalog) {
			continue
		}
		v.classify(c, hasData)
		if cp.Type == "PermissionSet" || cp.Type == "Profile" {
			for _, w := range metadeploy.AccessNotApplied(c.Messages) {
				v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: Unsupported, Severity: Blocker,
					Code: "credential-part-unsupported", Message: accessDropped + " " + w})
			}
		}
		if cp.Type == "AssignmentRules" {
			v.assignmentReasons(c, r.Files[cp.FileName], r.Catalog)
		}
		if cp.Type == "ApprovalProcess" {
			v.approvalReasons(c)
		}
		if cp.Type == "Flow" {
			v.flowReasons(r.Files[cp.FileName])
		}
		if cp.Type == "CustomObject" {
			v.children(cp, seen, hasData)
		}
	}
	for k := range v.Objects {
		if !createdObjects[k] {
			v.StoredObjects[k] = true
		}
	}
	for _, ns := range order {
		rows := packages[ns]
		v.add(Item{Area: "metadata", Type: "InstalledPackage", Name: ns, Classification: Unsupported, Severity: Blocker, Code: "package-not-run", Rows: &rows})
	}
	return v
}

func (v *MetadataView) add(it Item) {
	if it.Message == "" {
		it.Message = Codes[it.Code]
	}
	v.Items = append(v.Items, it)
}

func (v *MetadataView) failed(c metadeploy.Checked) {
	cp := c.Component
	if f := c.Credential; f != nil && f.Unsupported {
		v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: Unsupported, Severity: Blocker,
			Code: "credential-part-unsupported", Message: Codes["credential-part-unsupported"] + " " + f.Refusal})
		return
	}
	it := Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: Invalid, Severity: Blocker, Code: "metadata-invalid"}
	m := mdapi.DeployMessage{}
	if len(c.Messages) > 0 {
		m = c.Messages[0]
		for _, x := range c.Messages {
			if !x.Success {
				m = x
				break
			}
		}
	}
	it.Message = m.Problem
	if !damaged(m) {
		it.Classification, it.Code = Unsupported, "metadata-refused"
	}
	if m.LineNumber > 0 {
		it.Line = &m.LineNumber
	}
	if m.ColumnNumber > 0 {
		it.Column = &m.ColumnNumber
	}
	v.add(it)
}

// damaged reports a file that could not be read, unlike one that was read and
// that the deploy refuses.
func damaged(m mdapi.DeployMessage) bool {
	return m.Problem == "" || strings.HasPrefix(m.Problem, "Error parsing file: ")
}

// recordRule keeps an active rule for EvaluateRules, keyed by its item index.
// The item stays validation-rule-unsupported until the engine accepts the rule.
func (v *MetadataView) recordRule(index int, cp mdapi.Component) {
	obj, name, _ := strings.Cut(cp.FullName, ".")
	v.rules[index] = validation.Rule{Object: obj, Name: name, Active: true, Formula: cp.Node.Value("errorConditionFormula")}
}

func (v *MetadataView) fromRule(cp mdapi.Component, r rule, hasData func(string) bool) {
	if cp.Type == "ValidationRule" && r.Code == "validation-rule-unsupported" {
		v.recordRule(len(v.Items), cp)
	}
	sev := r.Severity
	if sev == "" {
		sev = Warning
		if hasData != nil && hasData(cp.FullName) {
			sev = Blocker
		}
	}
	v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: r.Class, Severity: sev, Code: r.Code})
}

func (v *MetadataView) classify(c metadeploy.Checked, hasData func(string) bool) {
	cp := c.Component
	// Applied email templates and folders still report what is sent and who
	// reads them (Plan 79), not the generic applied item.
	if cp.Type == "ValidationRule" || cp.Type == "EmailTemplate" || cp.Type == "EmailFolder" {
		v.fromRule(cp, match(cp.Type, cp.FullName, cp.Node), hasData)
		return
	}
	if cp.Type == "Territory2Rule" && c.Outcome == metadeploy.OutcomeApplied && metadeploy.TerritoryRuleInactive(c.Messages) {
		// Plan 82 (D82-13): the rule is loaded but places no account.
		v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: StoredNotEnforced, Severity: Warning, Code: "territory-rule-inactive"})
		return
	}
	if f := c.Credential; f != nil && f.SecretsNeeded && c.Outcome == metadeploy.OutcomeApplied {
		// Plan 104 (D104-11): applied, but unusable until Setup has its secrets.
		v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: Supported, Severity: Warning, Code: "credential-secrets-needed"})
		return
	}
	if c.Outcome == metadeploy.OutcomeApplied {
		if v.storedDefault(c) {
			return
		}
		v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: Supported, Severity: Info, Message: appliedMessage})
		return
	}
	if cp.Type == "Profile" && len(c.StoredElements) > 0 {
		var login, other []*mdapi.Node
		for _, e := range c.StoredElements {
			if slices.Contains(loginElements, e) {
				login = append(login, &mdapi.Node{Name: e})
			} else {
				other = append(other, &mdapi.Node{Name: e})
			}
		}
		if len(login) > 0 {
			v.fromRule(cp, match(cp.Type, cp.FullName, &mdapi.Node{Name: cp.Type, Children: login}), hasData)
		}
		if len(other) > 0 || len(login) == 0 {
			v.fromRule(cp, match(cp.Type, cp.FullName, &mdapi.Node{Name: cp.Type, Children: other}), hasData)
		}
		return
	}
	v.fromRule(cp, match(cp.Type, cp.FullName, cp.Node), hasData)
	if reason := metadeploy.StoredReason(c); reason != "" {
		// A formula the engine doesn't calculate yet: say why.
		last := &v.Items[len(v.Items)-1]
		last.Message = Codes[last.Code] + " " + reason
	}
	if it := &v.Items[len(v.Items)-1]; it.Code == "rollup-not-live" {
		if reason := storedReason(c.Messages); reason != "" {
			it.Message += " Reason: " + reason
		}
	}
}

// storedReason is the reason the deploy check gave for keeping a component
// stored: the text after " Reason: " in its Info message, period included.
func storedReason(ms []mdapi.DeployMessage) string {
	for _, m := range ms {
		if _, reason, ok := strings.Cut(m.Problem, " Reason: "); ok && m.ProblemType == "Info" {
			return reason
		}
	}
	return ""
}

// children classifies what an object file keeps inside itself, whether the
// object exists in SalesCompel (Account) or is stored whole (Case).
func (v *MetadataView) children(obj mdapi.Component, seen map[string]bool, hasData func(string) bool) {
	if obj.Node == nil {
		return
	}
	overrides := 0
	for _, n := range obj.Node.Children {
		if n.Name == "actionOverrides" {
			overrides++
			continue
		}
		kind := childElements[n.Name]
		isField := n.Name == "fields"
		if kind == "" && !isField {
			continue
		}
		if isField {
			kind = "CustomField"
		}
		name := obj.FullName + "." + n.Value("fullName")
		key := kind + "/" + name
		if seen[key] {
			continue
		}
		seen[key] = true
		cp := mdapi.Component{Type: kind, FullName: name, FileName: obj.FileName, Parent: obj.FullName, Node: n}
		if isField {
			v.field(obj.FullName, n.Value("fullName"), n, false)
			if r := match(kind, name, n); r.Code != "field-type-stored" {
				v.fromRule(cp, r, hasData)
			}
			continue
		}
		v.fromRule(cp, match(kind, name, n), hasData)
	}
	if key := "ActionOverride/" + obj.FullName; overrides > 0 && !seen[key] {
		seen[key] = true
		v.fromRule(mdapi.Component{Type: "ActionOverride", FullName: obj.FullName, FileName: obj.FileName, Parent: obj.FullName}, match("ActionOverride", obj.FullName, nil), hasData)
	}
}

// collect records what the component adds to the target schema.
func (v *MetadataView) collect(c metadeploy.Checked) {
	cp := c.Component
	switch cp.Type {
	case "CustomObject":
		fields := v.object(cp.FullName)
		// A custom object's Name comes from its nameField, not from a field
		// component, and every export of the object has the column.
		if cp.Node == nil {
			return
		}
		if nf := cp.Node.Child("nameField"); nf != nil {
			d := fieldDef(nf)
			d.Name = "Name"
			if d.Type == "Text" || d.Type == "" {
				d.Type, d.Length = "Text", 80
			}
			fields["name"] = d
		}
	case "CustomField":
		obj, field, ok := strings.Cut(cp.FullName, ".")
		if !ok {
			return
		}
		v.field(obj, field, cp.Node, c.Outcome == metadeploy.OutcomeStored)
	}
}

func (v *MetadataView) object(name string) FieldSet {
	k := strings.ToLower(name)
	if v.Objects[k] == nil {
		v.Objects[k] = FieldSet{}
	}
	return v.Objects[k]
}

func (v *MetadataView) field(obj, name string, n *mdapi.Node, stored bool) {
	d := fieldDef(n)
	d.Stored = stored
	d.Name = name
	v.object(obj)[strings.ToLower(name)] = d
	if stored || (n != nil && (n.Value("formula") != "" || d.Type == "Summary")) {
		v.Computed[strings.ToLower(obj+"."+name)] = true
	}
}

func fieldDef(n *mdapi.Node) FieldDef {
	var d FieldDef
	if n == nil {
		return d
	}
	d.ReferenceTo = n.Value("referenceTo")
	d.Type = n.Value("type")
	d.Length, _ = strconv.Atoi(n.Value("length"))
	d.Precision, _ = strconv.Atoi(n.Value("precision"))
	d.Scale, _ = strconv.Atoi(n.Value("scale"))
	if vs := n.Child("valueSet"); vs != nil {
		d.Restricted = vs.Value("restricted") == "true"
		if def := vs.Child("valueSetDefinition"); def != nil {
			for _, x := range def.Children {
				if x.Name != "value" {
					continue
				}
				name := x.Value("fullName")
				d.Values = append(d.Values, name)
				if x.Value("isActive") == "false" {
					d.Inactive = append(d.Inactive, name)
				}
			}
		}
	}
	return d
}

var customSuffixes = []string{"c", "r", "mdt", "e", "x", "b", "s", "kav", "dlm", "dll", "chn", "pc", "ka", "share", "history", "feed", "tag"}

// namespaceOf returns the package namespace of a component, or "".
func namespaceOf(cp mdapi.Component) string {
	if cp.Type == "InstalledPackage" {
		return cp.FullName
	}
	for _, seg := range strings.FieldsFunc(cp.FullName, func(r rune) bool { return r == '.' || r == '-' }) {
		if ns := segmentNamespace(seg); ns != "" {
			return ns
		}
	}
	return ""
}

func segmentNamespace(seg string) string {
	if strings.Contains(seg, " ") {
		return ""
	}
	parts := strings.Split(seg, "__")
	switch {
	case len(parts) >= 3 && parts[0] != "":
		return parts[0]
	case len(parts) == 2 && parts[0] != "" && !slices.Contains(customSuffixes, strings.ToLower(parts[1])):
		return parts[0]
	}
	return ""
}
