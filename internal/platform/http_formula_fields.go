package platform

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/validation"
)

// Formula field management for the Setup page (Plan 61): SalesCompel's own
// design, under candidate/formulaFields. Every call needs Modify All Data.

type formulaFieldBody struct {
	Object      string `json:"object"`
	Name        string `json:"name"`
	Label       string `json:"label"`
	Formula     string `json:"formula"`
	ReturnType  string `json:"returnType"`
	Precision   int    `json:"precision"`
	Scale       int    `json:"scale"`
	BlankAsZero bool   `json:"blankAsZero"`
}
type formulaFieldView struct {
	formulaFieldBody
	FullName   string `json:"fullName"`
	Calculated bool   `json:"calculated"`
	Reason     string `json:"reason"`
}

func (b formulaFieldBody) definition() formula.FieldDefinition {
	return formula.FieldDefinition{Name: b.Name, Label: b.Label, Source: b.Formula, ReturnType: b.ReturnType, Precision: b.Precision, Scale: b.Scale, BlankAsZero: b.BlankAsZero}
}

var formulaReturnNames = map[string]string{"number": "Number", "currency": "Currency", "percent": "Percent", "text": "Text", "date": "Date", "datetime": "DateTime", "checkbox": "Checkbox"}

func viewFormulaField(sf metadata.StoredField) (formulaFieldView, bool) {
	d, err := formula.ParseFieldDefinition(sf.Definition)
	if sf.Kind != "Formula" || err != nil {
		return formulaFieldView{}, false
	}
	returnType := d.ReturnType
	if known, ok := formulaReturnNames[strings.ToLower(returnType)]; ok {
		returnType = known
	}
	return formulaFieldView{
		formulaFieldBody: formulaFieldBody{sf.Object, sf.Name, sf.Label, d.Source, returnType, d.Precision, d.Scale, d.BlankAsZero},
		FullName:         sf.Object + "." + sf.Name, Calculated: sf.Live, Reason: sf.Reason,
	}, true
}

// formulaFieldViews lists the formula fields of object ("" for all), and
// only the one named full when it is set.
func formulaFieldViews(snap *metadata.Snapshot, object, full string) []formulaFieldView {
	out := []formulaFieldView{}
	for _, sf := range snap.Stored {
		if (object != "" && !strings.EqualFold(sf.Object, object)) || (full != "" && !strings.EqualFold(sf.Object+"."+sf.Name, full)) {
			continue
		}
		if v, ok := viewFormulaField(sf); ok {
			out = append(out, v)
		}
	}
	return out
}

// validFormulaField checks what the engine doesn't: the names and sizes.
func validFormulaField(snap *metadata.Snapshot, b *formulaFieldBody) error {
	o, err := snap.Object(b.Object)
	if err != nil || metadata.IsSetupObject(o.Name) || o.ID == "" || strings.EqualFold(o.Name, metadata.RecentlyViewedObject) || metadata.IsFlowView(o.Name) {
		return invalid("INVALID_TYPE", "This object can't have formula fields")
	}
	b.Object = o.Name
	known, ok := formulaReturnNames[strings.ToLower(b.ReturnType)]
	switch {
	case !metadata.ValidAPIName(b.Name) || !strings.HasSuffix(b.Name, "__c"):
		return invalid("INVALID_FIELD", "The field name must be a custom field API name ending in __c")
	case strings.TrimSpace(b.Label) == "" || utf8.RuneCountInString(b.Label) > 40:
		return invalid("INVALID_FIELD", "The label is required and can have up to 40 characters")
	case !ok:
		return invalid("INVALID_FIELD", "The return type must be Number, Currency, Percent, Text, Date, DateTime or Checkbox")
	case strings.TrimSpace(b.Formula) == "":
		return invalid("INVALID_FIELD", "The formula is required")
	}
	b.ReturnType = known
	if known == "Number" || known == "Currency" || known == "Percent" {
		if b.Precision < 1 || b.Precision > 18 || b.Scale < 0 || b.Scale > b.Precision {
			return invalid("INVALID_FIELD", "Precision must be 1 to 18 and scale 0 to the precision")
		}
	} else {
		b.Precision, b.Scale = 0, 0
	}
	return nil
}

func serveFormulaFields(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if !p.Perms.System().ModifyAllData {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", "Modify All Data is required"))
		return
	}
	if len(parts) > 1 {
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
		return
	}
	name := ""
	if len(parts) == 1 {
		name = parts[0]
	}
	notFound := problem(404, "NOT_FOUND", "Formula field not found")
	switch {
	case name == "check":
		if !method(w, r, "POST") {
			return
		}
		var in formulaFieldBody
		if err := readRuleBody(r, &in); err != nil {
			writeError(w, err)
			return
		}
		if _, err := p.Catalog.Object(in.Object); err != nil {
			writeError(w, invalid("INVALID_TYPE", "Unsupported object"))
			return
		}
		if in.Name == "" {
			in.Name = "Formula__c"
		}
		ps := formula.CheckField(p.Catalog, in.Object, in.definition())
		writeJSON(w, 200, map[string]any{"ok": len(ps) == 0, "problems": ruleDiagnostics(ps)})
		return
	case name == "":
		if !method(w, r, "GET", "POST") {
			return
		}
		if r.Method == "GET" {
			writeJSON(w, 200, formulaFieldViews(p.Catalog, r.URL.Query().Get("object"), ""))
			return
		}
	default:
		if !method(w, r, "GET", "PATCH", "DELETE") {
			return
		}
		if r.Method == "GET" {
			views := formulaFieldViews(p.Catalog, "", name)
			if len(views) == 0 {
				writeError(w, notFound)
				return
			}
			writeJSON(w, 200, views[0])
			return
		}
	}
	out, status, err := writeFormulaField(r.Context(), s, p, r, name)
	if errors.Is(err, pgx.ErrNoRows) {
		err = notFound
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if status == 204 {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, status, out)
}

// writeFormulaField creates, changes or deletes a formula field for the
// Setup page. It checks the change read-only as the runtime login, then
// queues it as a Metadata API deploy and waits for the metadata worker, the
// only process that holds the owner role. The deploy runs the same checks
// again against the catalog it applies to.
func writeFormulaField(ctx context.Context, s *Store, p Principal, r *http.Request, name string) (out any, status int, err error) {
	status = 200
	var zip []byte
	var full string
	err = s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
		snap := p.Catalog
		var body formulaFieldBody
		var old formulaFieldView
		existing := ""
		if name != "" {
			found := false
			for _, sf := range snap.Stored {
				if v, ok := viewFormulaField(sf); ok && strings.EqualFold(v.FullName, name) {
					old, body, found = v, v.formulaFieldBody, true
					if d, e := formula.ParseFieldDefinition(sf.Definition); e == nil {
						existing = d.XML
					}
				}
			}
			if !found {
				return pgx.ErrNoRows
			}
		}
		if r.Method == "DELETE" {
			if e := validation.GuardFieldDelete(ctx, sc.tx, snap, body.Object, body.Name); e != nil {
				return e
			}
			var e error
			zip, e = metadeploy.FormulaFieldChangeZip(body.Object, nil, body.Name)
			return e
		}
		if name == "" {
			body.BlankAsZero = true
		}
		if e := readRuleBody(r, &body); e != nil {
			return e
		}
		if name != "" && (!strings.EqualFold(body.Object, old.Object) || !strings.EqualFold(body.Name, old.Name)) {
			return invalid("INVALID_FIELD", "A formula field can't be renamed or moved")
		}
		if e := validFormulaField(snap, &body); e != nil {
			return e
		}
		if name == "" {
			taken := slices.ContainsFunc(snap.Stored, func(sf metadata.StoredField) bool {
				return strings.EqualFold(sf.Object, body.Object) && strings.EqualFold(sf.Name, body.Name)
			})
			if _, e := snap.Field(body.Object, body.Name); e == nil || taken {
				return invalid("DUPLICATE_VALUE", "A field with this name already exists")
			}
		} else {
			body.Name = old.Name // keep the stored spelling
		}
		ps := formula.CheckField(snap, body.Object, body.definition())
		for _, pr := range ps {
			if !formula.DeferredField(pr.Code) {
				out = map[string]any{"message": pr.Message, "problems": ruleDiagnostics(ps)}
				status = 400
				return nil
			}
		}
		if name != "" {
			// An edit must not take other calculated fields or rules with it.
			if !strings.EqualFold(body.ReturnType, old.ReturnType) {
				if e := validation.GuardFieldDelete(ctx, sc.tx, snap, body.Object, body.Name); e != nil {
					var api *APIError
					if errors.As(e, &api) {
						return invalid("FIELD_INTEGRITY_EXCEPTION", "The return type can't change while the field is used. "+api.Message)
					}
					return e
				}
			}
			if broken := formula.BrokenDependents(snap, body.Object, body.definition()); len(broken) > 0 {
				return invalid("FIELD_INTEGRITY_EXCEPTION", "This change would stop these formula fields from being calculated: "+strings.Join(broken, ", ")+".")
			}
		}
		node, e := metadeploy.FormulaFieldNode(existing, body.definition())
		if e != nil {
			return e
		}
		full = body.Object + "." + body.Name
		zip, e = metadeploy.FormulaFieldChangeZip(body.Object, node, "")
		return e
	})
	if err != nil || status == 400 {
		return out, status, err
	}
	if err = deployRuleChange(ctx, s, p, zip); err != nil {
		return nil, 0, err
	}
	if r.Method == "DELETE" {
		return nil, 204, nil
	}
	if name == "" {
		status = 201
	}
	err = s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(sc *Store, p Principal) error {
		views := formulaFieldViews(p.Catalog, "", full)
		if len(views) == 0 {
			return pgx.ErrNoRows
		}
		out = views[0]
		return nil
	})
	return out, status, err
}
