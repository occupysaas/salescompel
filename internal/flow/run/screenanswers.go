package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

func ReadAnswers(ctx context.Context, tx *records.Tx, g *flow.Graph, s State, raw map[string]json.RawMessage, check bool, now time.Time) (map[string]Answer, []FieldError, error) {
	d, err := openScreen(ctx, tx, g, s, now)
	if err != nil {
		return nil, nil, err
	}
	for name := range raw {
		if f, ok := d.fields[name]; !ok || f.Kind == "displayText" {
			return nil, nil, contract.Invalid("INVALID_INPUT", fmt.Sprintf("%q is not an input on this screen", name))
		}
	}
	view, err := d.view(false)
	if err != nil {
		return nil, nil, err
	}
	visible := screenVisibility(view, raw)
	answers := map[string]Answer{}
	codes := map[string]string{}
	for _, f := range d.screen.Fields {
		if f.Kind == "displayText" || !visible[f.Name] {
			continue
		}
		a, code, err := d.readAnswer(f, raw[f.Name])
		if err != nil {
			return nil, nil, err
		}
		if code != "" {
			codes[f.Name] = code
			continue
		}
		answers[f.Name] = a
	}
	if !check {
		return answers, nil, nil
	}
	// The formula runner sees all valid, rounded answers at once. Hidden,
	// absent and ill-typed answers clear any value from the previous visit.
	s.Values = maps.Clone(s.Values)
	if s.Values == nil {
		s.Values = map[string]value.Value{}
	}
	s.answer(g, answers)
	d.members[0].values = s.Values
	d.members[0].screenState = &s
	d.state = s
	d.evaluation = d.runner.evaluate(d.members)
	d.screenOutput = true
	var issues []FieldError
	for _, f := range d.screen.Fields {
		if !visible[f.Name] || f.Kind == "displayText" {
			continue
		}
		a := answers[f.Name]
		text, isText := a.Value.Param().(string)
		blank := a.Value.IsNull() || isText && strings.TrimSpace(text) == ""
		code := codes[f.Name]
		if code == "" {
			code = answerProblem(f, text, blank)
		}
		msg := ""
		if code == "" && !blank && f.Rule != nil {
			result := d.formula(&flow.Resource{Name: f.Name, Type: value.Type{Kind: value.KBoolean}, Formula: f.Rule})[0]
			if result.Param() != true {
				code = "RULE"
				msg = d.plain(f.RuleMessage)
			}
		}
		if code != "" {
			issues = append(issues, FieldError{f.Name, code, msg})
		}
	}
	if err := d.evaluationError(); err != nil {
		return nil, nil, err
	}
	return answers, issues, nil
}
func answerProblem(f flow.ScreenField, text string, blank bool) string {
	if blank && f.Required {
		return "REQUIRED"
	}
	if max := maxScreenLength(f.Kind); max > 0 && utf8.RuneCountInString(text) > max {
		return "TOO_LONG"
	}
	if blank {
		return ""
	}
	switch f.Kind {
	case "email":
		if !fieldtype.ValidEmail(text) {
			return "BAD_EMAIL"
		}
	case "url":
		u, err := url.ParseRequestURI(text)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return "BAD_URL"
		}
	}
	return ""
}
func (d *screenReader) readAnswer(f flow.ScreenField, raw json.RawMessage) (Answer, string, error) {
	if choiceField(f.Kind) {
		a, code := d.readChoice(f, raw)
		return a, code, nil
	}
	v, ok := screenScalar(f.Type, f.Name, raw)
	if !ok {
		return Answer{}, "BAD_VALUE", nil
	}
	if f.Kind == "lookup" && !v.IsNull() && v.Param() != "" {
		_, found, err := d.lookup(f, v)
		// The target Id is the only filter. A malformed submitted Id is
		// an answer error, just like a well-formed Id with no visible row.
		var fe *FlowError
		if errors.As(err, &fe) && fe.Code == "INVALID_QUERY_FILTER_OPERATOR" {
			return Answer{}, "NO_RECORD", nil
		}
		if err != nil {
			return Answer{}, "", err
		}
		if !found {
			return Answer{}, "NO_RECORD", nil
		}
	}
	return Answer{Value: v}, "", nil
}
func screenScalar(t value.Type, name string, raw json.RawMessage) (value.Value, bool) {
	if len(raw) == 0 {
		return value.Null(t), true
	}
	v, problem := value.FromJSON(t, name, raw)
	if problem != nil || inputContainsNUL(raw) {
		return value.Null(t), false
	}
	if !v.IsNull() && (t.Kind == value.KNumber || t.Kind == value.KCurrency) {
		v, problem = value.FromJSON(t, name, []byte(v.Text(t)))
	}
	return v, problem == nil
}

func choiceIDs(kind flow.FieldKind, raw json.RawMessage) ([]string, bool) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, true
	}
	if multiChoice(kind) {
		var ids []string
		if json.Unmarshal(raw, &ids) != nil {
			return nil, false
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if id == "" || seen[id] {
				return nil, false
			}
			seen[id] = true
		}
		return ids, true
	}
	var id string
	if json.Unmarshal(raw, &id) != nil {
		return nil, false
	}
	if id == "" {
		return nil, true
	}
	return []string{id}, true
}
func choiceText(wire any) string {
	if wire == nil {
		return ""
	}
	return fmt.Sprint(wire)
}
func (d *screenReader) readChoice(f flow.ScreenField, raw json.RawMessage) (Answer, string) {
	ids, ok := choiceIDs(f.Kind, raw)
	a := Answer{Value: value.Null(f.Type)}
	if !ok {
		return a, "BAD_CHOICE"
	}
	var parts []string
	for _, id := range ids {
		choices := d.offers[f.Name]
		k := slices.IndexFunc(choices, func(ch offeredChoice) bool { return ch.ID == id })
		if k < 0 {
			return Answer{}, "BAD_CHOICE"
		}
		ch := choices[k]
		a.Chosen = append(a.Chosen, ch.Chosen)
		if multiChoice(f.Kind) {
			parts = append(parts, choiceText(conditionValue(ch.value)))
		} else {
			a.Value = ch.value
		}
	}
	if len(parts) > 0 {
		a.Value = value.Text(strings.Join(parts, ";"))
	}
	return a, ""
}
