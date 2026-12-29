package platform

import (
	"context"
	"sort"

	"salescompel/internal/extsvc"
	"salescompel/internal/openapi"
)

// The JSON views of the External Services Setup endpoints. A default value
// of the document is never shown, nor any other value of it; its names are
// (operationIds, paths, parameter and property names).

type serviceSummaryView struct {
	Name             string `json:"name"`
	Label            string `json:"label"`
	Description      string `json:"description"`
	NamedCredential  string `json:"namedCredential"`
	Status           string `json:"status"`
	ProviderType     string `json:"providerType"`
	SystemVersion    int    `json:"systemVersion"`
	SourceVersion    string `json:"sourceVersion"`
	SourceFormat     string `json:"sourceFormat"`
	Operations       int    `json:"operations"`
	ActiveOperations int    `json:"activeOperations"`
}

type serviceInputView struct {
	Name     string `json:"name"`
	FlowName string `json:"flowName"`
	In       string `json:"in"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

type serviceOutputView struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type serviceOperationView struct {
	Name    string              `json:"name"`
	Label   string              `json:"label"`
	Method  string              `json:"method"`
	Path    string              `json:"path"`
	Active  bool                `json:"active"`
	Inputs  []serviceInputView  `json:"inputs"`
	Outputs []serviceOutputView `json:"outputs"`
}

type serviceFieldView struct {
	Name     string `json:"name"`
	FlowName string `json:"flowName"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

type serviceTypeView struct {
	Name    string             `json:"name"`
	Fields  []serviceFieldView `json:"fields"`
	MapType *string            `json:"mapType"`
}

type serviceNoteView struct {
	Code    string `json:"code"`
	Pointer string `json:"pointer"`
	Text    string `json:"text"`
}

// serviceDetailView is the summary's fields with the operations listed in
// place of their count.
type serviceDetailView struct {
	Name             string                 `json:"name"`
	Label            string                 `json:"label"`
	Description      string                 `json:"description"`
	NamedCredential  string                 `json:"namedCredential"`
	Status           string                 `json:"status"`
	ProviderType     string                 `json:"providerType"`
	SystemVersion    int                    `json:"systemVersion"`
	SourceVersion    string                 `json:"sourceVersion"`
	SourceFormat     string                 `json:"sourceFormat"`
	ActiveOperations int                    `json:"activeOperations"`
	ServiceBinding   *string                `json:"serviceBinding"`
	Revision         int64                  `json:"revision"`
	Operations       []serviceOperationView `json:"operations"`
	Types            []serviceTypeView      `json:"types"`
	Notes            []serviceNoteView      `json:"notes"`
	Warnings         []serviceNoteView      `json:"warnings"`
}

// typeText names a flow type: List<T>, an Apex-defined type's name, Integer,
// Double or Decimal for a number by its scale, else the kind.
func typeText(d extsvc.DataType) string {
	switch {
	case d.List:
		if d.Elem == nil {
			return "List<>"
		}
		return "List<" + typeText(*d.Elem) + ">"
	case d.Kind == extsvc.KindObject:
		return d.Object
	case d.Kind == extsvc.KindNumber && d.Scale == 0:
		return "Integer"
	case d.Kind == extsvc.KindNumber && d.Scale == extsvc.ScaleAny:
		return "Double"
	case d.Kind == extsvc.KindNumber:
		return "Decimal"
	}
	return string(d.Kind)
}

func noteViews(notes []openapi.Note) []serviceNoteView {
	out := make([]serviceNoteView, 0, len(notes))
	for _, n := range notes {
		out = append(out, serviceNoteView{Code: n.Code, Pointer: n.Pointer, Text: n.Text})
	}
	return out
}

// operationViews lists m's operations in model order.
func operationViews(m *extsvc.Model) []serviceOperationView {
	out := make([]serviceOperationView, 0, len(m.Operations))
	for _, o := range m.Operations {
		v := serviceOperationView{Name: o.Name, Label: o.Label, Method: o.Method, Path: o.Path, Active: o.Active,
			Inputs: make([]serviceInputView, 0, len(o.Inputs)), Outputs: make([]serviceOutputView, 0, len(o.Outputs))}
		for _, in := range o.Inputs {
			v.Inputs = append(v.Inputs, serviceInputView{Name: in.Name, FlowName: in.FlowName, In: in.In, Type: typeText(in.Type), Required: in.Required})
		}
		for _, res := range o.Outputs {
			v.Outputs = append(v.Outputs, serviceOutputView{Name: res.Name, Type: typeText(res.Type)})
		}
		out = append(out, v)
	}
	return out
}

// typeViews lists m's Apex-defined types sorted by name.
func typeViews(m *extsvc.Model) []serviceTypeView {
	out := make([]serviceTypeView, 0, len(m.Types))
	for _, t := range m.Types {
		v := serviceTypeView{Name: t.Name, Fields: make([]serviceFieldView, 0, len(t.Fields))}
		for _, f := range t.Fields {
			v.Fields = append(v.Fields, serviceFieldView{Name: f.Name, FlowName: f.FlowName, Type: typeText(f.Type), Required: f.Required})
		}
		if t.Map != nil {
			text := typeText(*t.Map)
			v.MapType = &text
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// serviceSummaries lists the registrations ordered by name.
func serviceSummaries(ctx context.Context, s *Store, p Principal) (any, error) {
	var rows []extsvc.Summary
	err := s.withinTx(ctx, p, serviceReadTx, func(sc *Store, p Principal) error {
		var err error
		rows, err = extsvc.List(ctx, sc.tx, p.Tenant)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]serviceSummaryView, 0, len(rows))
	for _, r := range rows {
		out = append(out, serviceSummaryView{Name: r.Name, Label: r.Label, Description: r.Description, NamedCredential: r.NamedCredential,
			Status: r.Status, ProviderType: r.ProviderType, SystemVersion: r.SystemVersion, SourceVersion: r.SourceVersion,
			SourceFormat: r.SourceFormat, Operations: r.Operations, ActiveOperations: r.ActiveOperations})
	}
	return out, nil
}

// serviceDetail is the detail view of the registration name in any case. A
// stored document this build can't model lists its stored operations with
// no inputs, outputs or types.
func serviceDetail(ctx context.Context, s *Store, p Principal, name string) (any, error) {
	var out *serviceDetailView
	err := s.withinTx(ctx, p, serviceReadTx, func(sc *Store, p Principal) error {
		stored, err := extsvc.Load(ctx, sc.tx, p.Tenant, name)
		if err != nil || stored == nil {
			return err
		}
		notes, warnings, err := extsvc.LoadNotes(ctx, sc.tx, p.Tenant, stored.ID)
		if err != nil {
			return err
		}
		v := &serviceDetailView{Name: stored.Name, Label: stored.Label, Description: stored.Description, NamedCredential: stored.NamedCredential,
			Status: stored.Status, ProviderType: stored.ProviderType, SystemVersion: stored.SystemVersion, SourceVersion: stored.SourceVersion,
			SourceFormat: stored.SourceFormat, Revision: stored.Revision, Notes: noteViews(notes), Warnings: noteViews(warnings),
			Types: []serviceTypeView{}}
		if stored.ServiceBinding != "" {
			binding := stored.ServiceBinding
			v.ServiceBinding = &binding
		}
		if m, err := stored.Model(); err == nil && m != nil {
			v.Operations, v.Types = operationViews(m), typeViews(m)
		} else {
			v.Operations = make([]serviceOperationView, 0, len(stored.Operations))
			for _, o := range stored.Operations {
				v.Operations = append(v.Operations, serviceOperationView{Name: o.Name, Active: o.Active,
					Inputs: []serviceInputView{}, Outputs: []serviceOutputView{}})
			}
		}
		for _, o := range v.Operations {
			if o.Active {
				v.ActiveOperations++
			}
		}
		out = v
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, serviceNotFound()
	}
	return out, nil
}
