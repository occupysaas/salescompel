package metadeploy

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"salescompel/internal/formula"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// Formula fields in a deploy (Plan 61). The definition is stored either way.
// A formula the engine accepts is calculated from the next catalog load. One
// it refuses for a feature a later plan adds is stored, not calculated, with
// the reason as an Info message; any other problem fails the component with
// the formula error, as Salesforce does.

const liveFormulaText = "Calculated by SalesCompel."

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
func formulaField(s *Snapshot, c mdapi.Component) (messages []mdapi.DeployMessage, refused string) {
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
