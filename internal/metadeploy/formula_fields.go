package metadeploy

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"salescompel/internal/formula"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
)

// Formula fields in a deploy (Plan 61). The definition is stored either way.
// A formula the engine accepts is calculated from the next catalog load. One
// it refuses for a feature a later plan adds is stored, not calculated, with
// the reason as an Info message; any other problem fails the component with
// the formula error, as Salesforce does.

const liveFormulaText = "Calculated by SalesCompel."

// StoredReason is why a checked formula field is stored and not calculated,
// or a duplicate rule stored and not run. It is "" for any other component.
func StoredReason(c Checked) string {
	formula := c.Component.Type == "CustomField" && c.Component.Node != nil && c.Component.Node.Child("formula") != nil
	if !formula && c.Component.Type != "DuplicateRule" {
		return ""
	}
	for _, m := range c.Messages {
		if reason, ok := strings.CutPrefix(m.Problem, storedText+" "); ok && m.ProblemType == "Info" {
			return reason
		}
	}
	return ""
}

// formulaDefinition reads the formula field a CustomField component defines.
func formulaDefinition(n *mdapi.Node) formula.FieldDefinition {
	precision, _ := strconv.Atoi(n.Value("precision"))
	scale, _ := strconv.Atoi(n.Value("scale"))
	return formula.FieldDefinition{
		Name: n.Value("fullName"), Label: n.Value("label"), Source: n.Value("formula"), ReturnType: n.Value("type"),
		Precision: precision, Scale: scale, BlankAsZero: !strings.EqualFold(n.Value("formulaTreatBlanksAs"), "BlankAsBlank"),
	}
}

// formulaField checks a formula field against the deploy's catalog and, when
// the engine accepts it, adds it there so later components can read it.
func formulaField(ctx context.Context, s *Snapshot, c mdapi.Component) (messages []mdapi.DeployMessage, refused string) {
	d := formulaDefinition(c.Node)
	o, err := s.Object(c.Parent)
	if err != nil {
		return info(c), ""
	}
	drop := func() {
		for i := range s.Objects {
			if s.Objects[i].Name == o.Name {
				s.Objects[i].Fields = slices.DeleteFunc(slices.Clone(s.Objects[i].Fields), func(f metadata.Field) bool { return f.Formula != nil && strings.EqualFold(f.Name, d.Name) })
			}
		}
	}
	problems := formula.CheckField(&s.Snapshot, o.Name, d)
	for _, p := range problems {
		if !formula.DeferredField(p.Code) {
			return nil, ruleProblemText(p)
		}
	}
	if old, err := s.Field(o.Name, d.Name); err == nil && old.Formula != nil {
		// An edit must not take other calculated fields or rules with it.
		if next, ok := d.Field(); !ok || next.Kind() != old.Kind() {
			if err := validation.GuardFieldDelete(ctx, s.Tx, &s.Snapshot, o.Name, d.Name); err != nil {
				return nil, deleteProblem(err)
			}
		}
		if broken := formula.BrokenDependents(&s.Snapshot, o.Name, d); len(broken) > 0 {
			return nil, "This change would stop these formula fields from being calculated: " + strings.Join(broken, ", ") + "."
		}
	}
	drop()
	if len(problems) > 0 {
		m := message(c)
		m.ProblemType = "Info"
		m.Problem = storedText + " " + problems[0].Message
		return []mdapi.DeployMessage{m}, ""
	}
	f, _ := d.Field()
	for i := range s.Objects {
		if s.Objects[i].Name == o.Name {
			s.Objects[i].Fields = append(s.Objects[i].Fields, f)
		}
	}
	m := message(c)
	m.ProblemType = "Info"
	m.Problem = liveFormulaText
	return []mdapi.DeployMessage{m}, ""
}

var formulaWord = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// orderFormulaFields moves formula fields after the other fields, and a
// formula field after the formula fields of the same deploy that it names,
// so each is checked against a catalog that already holds what it reads.
// cs is sorted by rank; a cycle keeps its order and fails the check.
func orderFormulaFields(cs []mdapi.Component) {
	isFormula := func(c mdapi.Component) bool {
		return c.Type == "CustomField" && c.Node != nil && c.Node.Child("formula") != nil
	}
	first := slices.IndexFunc(cs, func(c mdapi.Component) bool { return c.Type == "CustomField" })
	if first < 0 {
		return
	}
	end := first
	for end < len(cs) && cs[end].Type == "CustomField" {
		end++
	}
	fields := cs[first:end]
	sort.SliceStable(fields, func(i, k int) bool { return !isFormula(fields[i]) && isFormula(fields[k]) })
	start := slices.IndexFunc(fields, isFormula)
	if start < 0 {
		return
	}
	pending := slices.Clone(fields[start:])
	names := map[string]bool{}
	for _, c := range pending {
		names[strings.ToLower(c.Node.Value("fullName"))] = true
	}
	placed := map[string]bool{}
	out := fields[start:start]
	for len(pending) > 0 {
		progressed := false
		var next []mdapi.Component
		for _, c := range pending {
			self := strings.ToLower(c.Node.Value("fullName"))
			ready := true
			for _, w := range formulaWord.FindAllString(c.Node.Value("formula"), -1) {
				if w = strings.ToLower(w); w != self && names[w] && !placed[w] {
					ready = false
					break
				}
			}
			if !ready {
				next = append(next, c)
				continue
			}
			out = append(out, c)
			progressed = true
		}
		for _, c := range out {
			placed[strings.ToLower(c.Node.Value("fullName"))] = true
		}
		if !progressed {
			out = append(out, next...)
			break
		}
		pending = next
	}
}

var formulaReturnTypes = map[string]string{"number": "Number", "currency": "Currency", "percent": "Percent", "text": "Text", "date": "Date", "datetime": "DateTime", "checkbox": "Checkbox"}

// FormulaFieldNode is the CustomField element for a formula field the Setup
// page saves. existing is the field's stored XML, or "" for a new field: an
// edit keeps the elements the page doesn't show.
func FormulaFieldNode(existing string, d formula.FieldDefinition) (*mdapi.Node, error) {
	typ, ok := formulaReturnTypes[strings.ToLower(d.ReturnType)]
	if !ok {
		return nil, errors.New("unsupported formula return type")
	}
	n := node("fields", "fullName", d.Name)
	if existing != "" {
		old, err := mdapi.ParseTree(d.Name, []byte(existing))
		if err != nil {
			return nil, err
		}
		n = old
	}
	set := func(name, value string) {
		if c := n.Child(name); c != nil {
			c.Text = value
			return
		}
		n.Children = append(n.Children, &mdapi.Node{Name: name, Text: value})
	}
	unset := func(name string) {
		n.Children = slices.DeleteFunc(n.Children, func(c *mdapi.Node) bool { return c.Name == name })
	}
	set("fullName", d.Name)
	set("formula", d.Source)
	blanks := "BlankAsZero"
	if !d.BlankAsZero {
		blanks = "BlankAsBlank"
	}
	set("formulaTreatBlanksAs", blanks)
	set("label", d.Label)
	unset("precision")
	unset("scale")
	if typ == "Number" || typ == "Currency" || typ == "Percent" {
		set("precision", strconv.Itoa(d.Precision))
		set("scale", strconv.Itoa(d.Scale))
	}
	set("type", typ)
	return n, nil
}

// FormulaFieldChangeZip builds the deploy for one Setup change to a formula
// field on object: save (when not nil) is its CustomField element, and remove
// (when not "") is the field name a destructive manifest deletes. The Setup
// page sends its writes through the metadata worker this way, because the
// runtime login can't take the owner role.
func FormulaFieldChangeZip(object string, save *mdapi.Node, remove string) ([]byte, error) {
	files := map[string][]byte{}
	manifest := mdapi.Package{Version: "65.0"}
	if save != nil {
		manifest.Types = []mdapi.PackageType{{Name: "CustomField", Members: []string{object + "." + save.Value("fullName")}}}
		files["objects/"+object+".object"] = (&mdapi.Node{Name: "CustomObject", Children: []*mdapi.Node{save}}).Marshal()
	}
	files["package.xml"] = manifest.Marshal()
	if remove != "" {
		gone := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: "CustomField", Members: []string{object + "." + remove}}}}
		files["destructiveChanges.xml"] = gone.Marshal()
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, err := w.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
