package platform

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/credentials"
	"salescompel/internal/extsvc"
	"salescompel/internal/jsonstrict"
	"salescompel/internal/openapi"
)

// Setup endpoints of External Service registrations (Plan 105 Task 29):
// candidate/externalServices. Every call needs Modify All Data. A body is
// checked by building the registration file a deploy would hold and parsing
// and converting it, so deploy and Setup share their refusals; a write then
// goes to the metadata worker as a deploy (D105-16). No error and no answer
// quotes a value of a document or a sample: only codes, JSON pointers and
// the names of elements, operations, types and properties.

// externalServicesPath is the path of the list; every route is under it.
const externalServicesPath = apiBase + "candidate/externalServices"

// externalServiceBodyLimit caps a request body: the document limit plus a
// margin (spec "Setup", G105-12).
const externalServiceBodyLimit = 12 << 20

const msgServiceTooLarge = "The request body is larger than 12 MB"

type serviceOperationBody struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

type calloutQueryBody struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

// calloutBody is the HTTP Callout form (extsvc.CalloutForm).
type calloutBody struct {
	Label          string             `json:"label"`
	Method         string             `json:"method"`
	Path           string             `json:"path"`
	Query          []calloutQueryBody `json:"query"`
	RequestSample  *string            `json:"requestSample"`
	ResponseSample string             `json:"responseSample"`
	Overrides      map[string]string  `json:"overrides"`
}

// serviceBody is a create, update or validate request. A nil field is not
// given; nil Operations means "not given", an empty list means none.
type serviceBody struct {
	Name            *string                `json:"name"`
	Label           *string                `json:"label"`
	Description     *string                `json:"description"`
	NamedCredential *string                `json:"namedCredential"`
	Status          *string                `json:"status"`
	Schema          *string                `json:"schema"`
	ServiceBinding  *string                `json:"serviceBinding"`
	Operations      []serviceOperationBody `json:"operations"`
	HTTPCallout     *calloutBody           `json:"httpCallout"`
}

// inferBody is a request of httpCallout/infer.
type inferBody struct {
	Name        string       `json:"name"`
	HTTPCallout *calloutBody `json:"httpCallout"`
}

func serviceNotFound() error { return problem(404, "NOT_FOUND", "External Service not found") }

func routeNotFound() error {
	return problem(404, "NOT_FOUND", "The requested resource does not exist")
}

// readServiceBody reads a JSON body of at most externalServiceBodyLimit
// bytes. A declared length over the limit is refused before the body is
// read; a longer body is cut off at the limit and refused (413).
func readServiceBody(r *http.Request, v any) error {
	tooBig := problem(413, "REQUEST_ENTITY_TOO_LARGE", msgServiceTooLarge)
	if r.ContentLength > externalServiceBodyLimit {
		return tooBig
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, externalServiceBodyLimit+1))
	var big *http.MaxBytesError
	if errors.As(err, &big) || len(raw) > externalServiceBodyLimit {
		return tooBig
	}
	if err != nil || jsonstrict.Decode(raw, v) != nil {
		return invalid("JSON_PARSER_ERROR", "Expected a JSON object")
	}
	return nil
}

func serveExternalServices(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if !p.Perms.System().ModifyAllData {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", msgNoModifyAll))
		return
	}
	for _, part := range parts {
		if part == "" {
			writeError(w, routeNotFound())
			return
		}
	}
	ctx := r.Context()
	var out any
	status := 200
	var err error
	switch {
	case len(parts) == 0:
		if !method(w, r, "GET", "POST") {
			return
		}
		if r.Method == "GET" {
			out, err = serviceSummaries(ctx, s, p)
		} else {
			out, err = writeExternalService(ctx, s, p, r, "")
			status = 201
		}
	// validate and httpCallout/infer take only POST, which a registration's
	// own path never takes, so a registration may be named validate or
	// httpCallout: its GET, PATCH and DELETE reach it below.
	case len(parts) == 1 && parts[0] == "validate" && r.Method == "POST":
		out, err = validateExternalService(ctx, s, p, r)
	case len(parts) == 2 && parts[0] == "httpCallout" && parts[1] == "infer":
		if !method(w, r, "POST") {
			return
		}
		out, err = inferHTTPCallout(r)
	case len(parts) == 1:
		if !method(w, r, "GET", "PATCH", "DELETE") {
			return
		}
		switch r.Method {
		case "GET":
			out, err = serviceDetail(ctx, s, p, parts[0])
		case "DELETE":
			err = deleteExternalService(ctx, s, p, parts[0])
			status = 204
		default:
			out, err = writeExternalService(ctx, s, p, r, parts[0])
		}
	case len(parts) == 2 && (parts[1] == "document" || parts[1] == "source"):
		if !method(w, r, "GET") {
			return
		}
		if err = downloadExternalService(ctx, s, p, w, parts[0], parts[1] == "source"); err != nil {
			writeError(w, err)
		}
		return
	default:
		err = routeNotFound()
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

// serviceValidation is the answer of validate.
type serviceValidation struct {
	Valid         bool                   `json:"valid"`
	SourceVersion string                 `json:"sourceVersion"`
	SourceFormat  string                 `json:"sourceFormat"`
	Errors        []serviceIssue         `json:"errors"`
	Warnings      []serviceNoteView      `json:"warnings"`
	Notes         []serviceNoteView      `json:"notes"`
	MediaTypes    []string               `json:"mediaTypes"`
	Operations    []serviceOperationView `json:"operations"`
}

// validateName stands in for a name that validate's body leaves out.
const validateName = "Service"

// validateExternalService checks a body as a write would, and as the deploy
// would (Named Credential, update rules, counts), and writes nothing. A name
// that a stored registration has makes it an update preview. As a write
// does, it reads the stored row in one short read-only transaction, builds,
// converts and models with none open, and then checks the Named Credential
// and the counts in a second short one, so the conversion never holds a
// connection or the catalog lock.
func validateExternalService(ctx context.Context, s *Store, p Principal, r *http.Request) (any, error) {
	var b serviceBody
	if err := readServiceBody(r, &b); err != nil {
		return nil, err
	}
	out := &serviceValidation{Errors: []serviceIssue{}, Warnings: []serviceNoteView{}, Notes: []serviceNoteView{},
		MediaTypes: []string{}, Operations: []serviceOperationView{}}
	named := b.Name != nil && *b.Name != ""
	name := validateName
	if named {
		name = *b.Name
	}
	// (a) The stored row, when the body names one. A pending row is not
	// refused: validate only previews.
	var stored *extsvc.Stored
	if named {
		err := s.withinTx(ctx, p, serviceReadTx, func(sc *Store, p Principal) error {
			var err error
			stored, err = extsvc.Load(ctx, sc.tx, p.Tenant, name)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	// (b) Build, convert and model with no transaction open.
	f, err := serviceMetadata(name, &b, stored)
	if err != nil {
		issue, ok := metadataIssue(err)
		if !ok {
			return nil, err
		}
		out.Errors = append(out.Errors, issue)
		return out, nil
	}
	res, model, issues := convertSetupService(f.md)
	if res != nil {
		out.SourceVersion, out.SourceFormat = res.SourceVersion, res.SourceFormat
		out.Notes = noteViews(res.Notes)
		out.Warnings = noteViews(res.Warnings)
		out.MediaTypes = mediaTypes(res.Blockers)
	}
	out.Errors = append(out.Errors, issues...)
	checked := model != nil && len(issues) == 0
	var refused []serviceIssue
	if checked {
		f.inheritOperations(model)
		out.Warnings = append(out.Warnings, noteViews(model.Warnings)...)
		out.Operations = operationViews(model)
		if stored != nil {
			if old, err := stored.Model(); err == nil && old != nil {
				for _, ref := range extsvc.CheckUpdate(old, model) {
					refused = append(refused, serviceIssue{Code: ref.Code,
						Message: strings.TrimPrefix(ref.Error(), "extsvc: update refused ")})
				}
			}
		}
	}
	// (c) The Named Credential and the counts, in a short read.
	err = s.withinTx(ctx, p, serviceReadTx, func(sc *Store, p Principal) error {
		tx := sc.tx
		known, err := credentials.NamedExists(ctx, tx, p.Tenant, f.md.NamedCredential)
		if err != nil {
			return err
		}
		if !known {
			out.Errors = append(out.Errors, serviceIssue{Code: "field", Pointer: "namedCredential",
				Message: "In field: namedCredential - no NamedCredential named " + f.md.NamedCredential + " found"})
		}
		if !checked {
			return nil
		}
		out.Errors = append(out.Errors, refused...)
		usages, err := extsvc.Usages(ctx, tx, p.Tenant)
		if err != nil {
			return err
		}
		others := extsvc.Usage{}
		for k, u := range usages {
			if k != extsvc.FoldName(name) {
				others = others.Plus(u)
			}
		}
		if err := externalServiceLimits.Check(others.Plus(model.Usage())); err != nil {
			out.Errors = append(out.Errors, serviceIssue{Code: "limit", Message: err.Error()})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Valid = len(out.Errors) == 0
	return out, nil
}

// serviceInference is the answer of httpCallout/infer.
type serviceInference struct {
	Valid      bool                   `json:"valid"`
	Errors     []serviceIssue         `json:"errors"`
	Document   *string                `json:"document"`
	Operations []serviceOperationView `json:"operations"`
	Types      []serviceTypeView      `json:"types"`
}

// inferHTTPCallout infers the document of an HTTP Callout form and shows
// its operation and types. It reads no table. The document is returned as
// its JSON text; it holds no value of a sample.
func inferHTTPCallout(r *http.Request) (any, error) {
	var b inferBody
	if err := readServiceBody(r, &b); err != nil {
		return nil, err
	}
	out := &serviceInference{Errors: []serviceIssue{}, Operations: []serviceOperationView{}, Types: []serviceTypeView{}}
	if b.HTTPCallout == nil {
		out.Errors = append(out.Errors, serviceIssue{Code: "field", Pointer: "httpCallout", Message: "Required field httpCallout is missing"})
		return out, nil
	}
	form := calloutForm(b.Name, "", b.HTTPCallout)
	doc, err := extsvc.Infer(form)
	if err != nil {
		issue, ok := metadataIssue(err)
		if !ok {
			return nil, err
		}
		out.Errors = append(out.Errors, issue)
		return out, nil
	}
	res, err := openapi.Convert(doc, openapi.Options{})
	if err != nil {
		return nil, err
	}
	model, _, err := extsvc.Build(extsvc.Registration{Name: form.Service, ProviderType: extsvc.ProviderSchemaInferred,
		SourceVersion: res.SourceVersion, Active: map[string]bool{extsvc.CalloutOperationName(form.Label): true}}, res.Document)
	if err != nil {
		return nil, err
	}
	text := string(doc)
	out.Valid, out.Document = true, &text
	out.Operations, out.Types = operationViews(model), typeViews(model)
	return out, nil
}

// serviceReadTx is the transaction of an External Services Setup read.
var serviceReadTx = pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}

// downloadExternalService sends the stored source (in its own format) or
// the converted 3.2 document (JSON) as an attachment named after the
// registration (serviceAttachment).
func downloadExternalService(ctx context.Context, s *Store, p Principal, w http.ResponseWriter, name string, source bool) error {
	var stored *extsvc.Stored
	err := s.withinTx(ctx, p, serviceReadTx, func(sc *Store, p Principal) error {
		var err error
		stored, err = extsvc.Load(ctx, sc.tx, p.Tenant, name)
		return err
	})
	if err != nil {
		return err
	}
	if stored == nil {
		return serviceNotFound()
	}
	body, kind, ext := stored.Document, "application/json", "json"
	if source {
		body = stored.Source
		if stored.SourceFormat == "yaml" {
			kind, ext = "application/yaml", "yaml"
		}
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", serviceAttachment(stored.Name, ext))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(200)
	_, _ = w.Write(body)
	return nil
}

// serviceAttachment is the Content-Disposition of a download: the registration
// name when it is a valid one (letters, digits and underscores only), else a
// fixed name, so a stored name never reaches the header unchecked.
func serviceAttachment(name, ext string) string {
	if !extsvc.ValidName(name) {
		name = "external_service"
	}
	return `attachment; filename="` + name + "." + ext + `"`
}
