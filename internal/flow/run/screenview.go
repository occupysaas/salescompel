package run

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/richtext"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

type ScreenView struct {
	Name   string      `json:"name"`
	Back   bool        `json:"back"`
	Pause  bool        `json:"pause"`
	Last   bool        `json:"last"`
	Fields []FieldView `json:"fields"`
}
type FieldView struct {
	Name       string          `json:"name"`
	Type       flow.FieldKind  `json:"type"`
	Label      string          `json:"label"`
	Help       string          `json:"help"`
	Required   bool            `json:"required"`
	Scale      int             `json:"scale"`
	MaxLength  int             `json:"maxLength"`
	Value      any             `json:"value"`
	ValueLabel string          `json:"valueLabel"`
	Choices    []ChoiceView    `json:"choices"`
	Content    []richtext.Node `json:"content"`
	Visible    *VisibleView    `json:"visible"`
}
type ChoiceView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value any    `json:"value,omitempty"`
}
type VisibleView struct {
	Logic      string          `json:"logic"`
	Conditions []ConditionView `json:"conditions"`
}
type ConditionView struct {
	Field      string `json:"field"`
	Operator   string `json:"operator"`
	Value      any    `json:"value,omitempty"`
	ValueField string `json:"valueField,omitempty"`
	Result     *bool  `json:"result"`
}
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type screenReader struct {
	*evaluation
	state  State
	screen *flow.ScreenOp
	fields map[string]flow.ScreenField
	// Offers stay in the transaction. Only visibility operands need their values on the wire.
	offers map[string][]offeredChoice
}

func openScreen(ctx context.Context, tx *records.Tx, g *flow.Graph, s State, now time.Time) (*screenReader, error) {
	node := g.Nodes[s.Screen]
	if node == nil || node.Screen == nil {
		return nil, fmt.Errorf("interview has no current screen %q", s.Screen)
	}
	i := &interview{screenState: &s, guid: s.GUID, values: s.Values, loops: s.Loops, element: s.Screen, elementKind: "screens"}
	r := &runner{ctx: ctx, g: g, now: now, mode: runMode(g, records.ModeUser), members: []*interview{i}, budget: &budget{}}
	if tx != nil {
		r.ctx, r.auto = tx.Automation(ctx)
		r.q = tx.FormulaQuerier()
	}
	d := &screenReader{evaluation: r.evaluate(r.members), state: s, screen: node.Screen, fields: map[string]flow.ScreenField{}, offers: map[string][]offeredChoice{}}
	d.screenOutput = true
	for _, f := range d.screen.Fields {
		d.fields[f.Name] = f
	}
	return d, nil
}
func (d *screenReader) fault(code, message string) *FlowError {
	return &FlowError{Code: code, Message: message, Element: d.state.Screen, ElementKind: "screens"}
}

func (d *screenReader) evaluationError() error {
	if d.err != nil {
		return d.err
	}
	if errs := d.members[0].result.Errors; len(errs) > 0 {
		return &FlowError{errs[0].StatusCode, errs[0].Message, errs[0].Element, errs[0].ElementKind}
	}
	return nil
}
func (d *screenReader) content(parts []flow.Part, display bool) []richtext.Node {
	seg := make([]richtext.Segment, 0, len(parts))
	for _, part := range parts {
		if part.Ref == "" {
			seg = append(seg, richtext.Segment{Text: part.Text})
			continue
		}
		v := d.ref(part.Ref)[0]
		text := d.mergeText(v)
		if display {
			if v.Type().Kind == value.KDate && !v.IsNull() {
				if day, err := time.Parse(time.DateOnly, text); err == nil {
					text = day.Format("January 2, 2006")
				}
			}
			if res := d.g.Resources[part.Ref]; res != nil && res.Kind == flow.ScreenInput {
				for _, answers := range d.state.Answers {
					if a, ok := answers[res.Name]; ok && len(a.Chosen) > 0 {
						labels := make([]string, len(a.Chosen))
						for j, c := range a.Chosen {
							labels[j] = c.Label
						}
						text = strings.Join(labels, ";")
						break
					}
				}
			}
		}
		seg = append(seg, richtext.Segment{Text: text, Literal: true})
	}
	return richtext.Parse(seg)
}
func (d *screenReader) plain(parts []flow.Part) string {
	var text strings.Builder
	boundary := false
	var walk func([]richtext.Node)
	walk = func(nodes []richtext.Node) {
		for _, n := range nodes {
			block := n.Tag == "p" || n.Tag == "li"
			if block {
				boundary = true
			}
			chunk := n.Text
			if n.Tag == "br" {
				chunk = "\n"
			}
			if chunk != "" {
				if boundary && text.Len() > 0 && !strings.HasSuffix(text.String(), "\n") && !strings.HasPrefix(chunk, "\n") {
					text.WriteByte('\n')
				}
				boundary = false
				text.WriteString(chunk)
			}
			walk(n.Children)
			if block {
				boundary = true
			}
		}
	}
	walk(d.content(parts, false))
	return text.String()
}
func maxScreenLength(kind flow.FieldKind) int {
	switch kind {
	case "text", "email", "url", "phone":
		return 255
	case "longText":
		return 131072
	}
	return 0
}
func multiChoice(kind flow.FieldKind) bool { return kind == "checkboxGroup" || kind == "multiselect" }
func choiceField(kind flow.FieldKind) bool {
	return kind == "dropdown" || kind == "radio" || multiChoice(kind)
}

func DescribeScreen(ctx context.Context, tx *records.Tx, g *flow.Graph, s State, now time.Time) (ScreenView, error) {
	d, err := openScreen(ctx, tx, g, s, now)
	if err != nil {
		return ScreenView{}, err
	}
	return d.view(true)
}

// Both entry points resolve rules and offers against the same saved interview.
func (d *screenReader) view(describe bool) (ScreenView, error) {
	v := ScreenView{Name: d.state.Screen, Back: d.screen.Back && len(d.state.Path) > 1, Pause: d.screen.Pause, Last: d.screen.Last, Fields: make([]FieldView, 0, len(d.fields))}
	readValue := map[string]bool{}
	for _, f := range d.screen.Fields {
		fv := FieldView{Name: f.Name, Type: f.Kind, Required: f.Required, Scale: f.Type.Scale, MaxLength: maxScreenLength(f.Kind)}
		if len(f.Visible) > 0 {
			rule := &VisibleView{Logic: f.VisibleLogic}
			for _, cond := range f.Visible {
				cv, err := d.condition(cond)
				if err != nil {
					return ScreenView{}, err
				}
				rule.Conditions = append(rule.Conditions, cv)
				if cv.Operator != "WasSelected" {
					readValue[cv.Field] = true
				}
				readValue[cv.ValueField] = true
			}
			fv.Visible = rule
		}
		v.Fields = append(v.Fields, fv)
	}
	for j, f := range d.screen.Fields {
		fv := &v.Fields[j]
		if choiceField(f.Kind) {
			choices, err := d.choices(f)
			if err != nil {
				return ScreenView{}, err
			}
			d.offers[f.Name] = choices
			fv.Choices = make([]ChoiceView, 0, len(choices))
			for _, ch := range choices {
				cv := ChoiceView{ID: ch.ID, Label: ch.Label}
				if readValue[f.Name] {
					cv.Value = conditionValue(ch.value)
				}
				fv.Choices = append(fv.Choices, cv)
			}
		}
		if !describe {
			continue
		}
		fv.Label = d.plain(f.Label)
		fv.Help = d.plain(f.Help)
		if f.Kind == "displayText" {
			fv.Content = d.content(f.Text, true)
			continue
		}
		if err := d.initialValue(f, fv); err != nil {
			return ScreenView{}, err
		}
	}
	if err := d.evaluationError(); err != nil {
		return ScreenView{}, err
	}
	return v, nil
}

func (d *screenReader) initialValue(f flow.ScreenField, fv *FieldView) error {
	a := Answer{Value: value.Null(f.Type)}
	saved, visited := d.state.Answers[d.state.Screen]
	if visited {
		a = saved[f.Name]
	} else if f.Default != nil {
		a.Value = d.operand(*f.Default)[0]
		if !a.Value.IsNull() && !f.Type.Accepts(a.Value.Type()) {
			return d.fault("UNKNOWN_EXCEPTION", "incompatible default for screen field "+f.Name)
		}
		if choiceField(f.Kind) {
			for _, ch := range d.offers[f.Name] {
				match, _ := value.Compare("EqualTo", ch.value, a.Value)
				if d.g.Choices[f.Default.Ref] != nil {
					match = ch.ID == f.Default.Ref
				}
				if match {
					a.Chosen = []Chosen{ch.Chosen}
					break
				}
			}
		}
	}
	if choiceField(f.Kind) {
		var ids []string
		for _, c := range a.Chosen {
			if slices.ContainsFunc(fv.Choices, func(ch ChoiceView) bool { return ch.ID == c.ID }) {
				ids = append(ids, c.ID)
			}
		}
		if len(ids) > 0 {
			if multiChoice(f.Kind) {
				fv.Value = ids
			} else {
				fv.Value = ids[0]
			}
		}
		return nil
	}
	if f.Kind == "lookup" && !a.Value.IsNull() {
		label, ok, err := d.lookup(f, a.Value)
		if err != nil || !ok {
			return err
		}
		fv.ValueLabel = label
	}
	fv.Value = a.Value.Wire(f.Type)
	return nil
}
