package metadeploy

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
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
// or "" when the component is not one.
func StoredReason(c Checked) string {
	if c.Component.Type != "CustomField" || c.Component.Node == nil || c.Component.Node.Child("formula") == nil {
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

// SaveFormulaField writes a formula field's definition for the Setup page,
// in the form a deploy stores, so retrieve returns it. An edit keeps the
// elements of the stored definition that the page doesn't show. The caller
// has checked the formula. It reports pgx.ErrNoRows for an edit of a
// formula field that doesn't exist.
func SaveFormulaField(ctx context.Context, tx pgx.Tx, tenant, object string, d formula.FieldDefinition, create bool) error {
	snap, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		return err
	}
	o, err := snap.Object(object)
	if err != nil {
		return err
	}
	typ, ok := formulaReturnTypes[strings.ToLower(d.ReturnType)]
	if !ok {
		return errors.New("unsupported formula return type")
	}
	full := o.Name + "." + d.Name
	n := node("fields", "fullName", d.Name)
	if !create {
		var stored string
		if err = tx.QueryRow(ctx, "select api_name from sc_catalog.artifacts where tenant_id=$1 and object_id=$2 and lower(api_name)=lower($3) and kind='Formula' and not active", tenant, o.ID, d.Name).Scan(&stored); err != nil {
			return err
		}
		d.Name, full = stored, o.Name+"."+stored
		n = node("fields", "fullName", d.Name)
		if old, err := remainder(ctx, tx, tenant, "CustomField", full); err != nil {
			return err
		} else if old != nil {
			n = old
		}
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
	xml := string(n.Marshal())
	raw, _ := json.Marshal(map[string]string{"name": d.Name, "label": d.Label, "type": "Formula", "xml": xml})
	if create {
		if _, err = metadata.CreateMetadataStoredFieldTx(ctx, tx, tenant, o.Name, raw); err != nil {
			return err
		}
	} else if _, err = tx.Exec(ctx, "update sc_catalog.artifacts set source=$4 where tenant_id=$1 and object_id=$2 and api_name=$3 and kind='Formula' and not active", tenant, o.ID, d.Name, raw); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into sc_setup.metadata_remainders values($1,'CustomField',$2,$3) on conflict(tenant_id,type,full_name) do update set xml=excluded.xml`, tenant, full, xml)
	return err
}

// DeleteFormulaField removes a formula field's definition and its stored
// metadata text. The caller runs the delete guard first.
func DeleteFormulaField(ctx context.Context, tx pgx.Tx, tenant, object, name string) error {
	if err := metadata.DeleteFormulaFieldTx(ctx, tx, tenant, object, name); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "delete from sc_setup.metadata_remainders where tenant_id=$1 and type='CustomField' and lower(full_name)=lower($2)", tenant, object+"."+name)
	return err
}
