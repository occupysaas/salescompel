package bulk

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

var (
	delimiters      = map[string]bool{"BACKQUOTE": true, "CARET": true, "COMMA": true, "PIPE": true, "SEMICOLON": true, "TAB": true}
	lineEndings     = map[string]bool{"LF": true, "CRLF": true}
	ingestOps       = map[string]bool{"insert": true, "update": true, "upsert": true, "delete": true, "hardDelete": true}
	queryOps        = map[string]bool{"query": true, "queryAll": true}
	accessForIngest = map[string]string{"insert": "create", "update": "update", "upsert": "create", "delete": "delete", "hardDelete": "delete"}
)

// validate checks spec as Salesforce does at job creation and returns the
// job it describes, not yet stored. The order follows the request: JSON
// value faults first, then the content type, then the job's own faults.
func (s *Service) validate(ctx context.Context, p policy.Principal, spec JobSpec) (Job, error) {
	j := Job{Tenant: p.Tenant, Kind: spec.Kind, Operation: spec.Operation, ColumnDelimiter: or(spec.ColumnDelimiter, "COMMA"),
		LineEnding: or(spec.LineEnding, "LF"), ContentType: or(spec.ContentType, "CSV"), APIVersion: or(spec.APIVersion, DefaultAPIVersion),
		Options: spec.Options}
	if spec.Kind != KindIngest && spec.Kind != KindQuery {
		return Job{}, fmt.Errorf("bulk: unknown job kind %q", spec.Kind)
	}
	if !delimiters[j.ColumnDelimiter] || !lineEndings[j.LineEnding] {
		return Job{}, errBadValue()
	}
	if j.Operation != "" && !ingestOps[j.Operation] && !queryOps[j.Operation] {
		return Job{}, apiError("Invalid value: '%s' supplied for property: 'operation'", j.Operation)
	}
	if j.ContentType != "CSV" {
		return Job{}, fault(http.StatusBadRequest, "UNSUPPORTEDCONTENTTYPE", "UnsupportedContentType : "+j.ContentType+" is not a valid Content-Type")
	}
	if p.Role != "" {
		j.CreatorRole = p.Role
	} else {
		j.CreatedByID = p.User
	}
	if spec.Kind == KindQuery {
		return j, s.validateQuery(ctx, p, spec, &j)
	}
	return j, s.validateIngest(ctx, p, spec, &j)
}

func (s *Service) validateIngest(ctx context.Context, p policy.Principal, spec JobSpec, j *Job) error {
	switch {
	case j.Operation == "":
		return invalidJob("InvalidJob : Operation not specified")
	case !ingestOps[j.Operation]:
		return fault(http.StatusBadRequest, "INVALIDOPERATION", j.Operation+" is not a supported operation")
	case spec.Object == "":
		return invalidJob("InvalidJob : Object not specified")
	}
	o, e := s.Records.Describe(ctx, p, spec.Object)
	if errors.Is(e, ErrUnknownObject) {
		return invalidJob("InvalidJob : Unable to find object: %s", spec.Object)
	} else if e != nil {
		return e
	}
	j.Object = o.Name
	if j.Operation == "hardDelete" && !p.Perms.System().ModifyAllData {
		// SalesCompel has no separate Bulk API Hard Delete permission (D32-25).
		return fault(http.StatusBadRequest, "FEATURENOTENABLED", "FeatureNotEnabled : hardDelete operation requires special user profile permission, please contact your system administrator")
	}
	need := accessForIngest[j.Operation]
	if j.Operation == "upsert" && o.Createable && !o.Updateable {
		need = "update"
	}
	if allowed := map[string]bool{"create": o.Createable, "update": o.Updateable, "delete": o.Deletable}; !allowed[need] {
		return invalidJob("InvalidJob : No %s access for object:%s", need, o.Name)
	}
	if j.Operation != "upsert" {
		// externalIdFieldName on other operations is accepted and ignored
		return s.checkAssignmentRule(ctx, p, spec, j)
	}
	if spec.ExternalIDField == "" {
		return invalidJob("InvalidJob : External ID was blank for %s. An External ID must be specified for upsert.", o.Name)
	}
	f, ok := field(o, spec.ExternalIDField)
	if !ok {
		return invalidJob("InvalidJob : Field name provided, %s does not match an External ID for %s", spec.ExternalIDField, o.Name)
	}
	if !records.IsExternalKey(o, f.Name) {
		return invalidJob("InvalidJob : Field name provided, %s does not match an External ID, Salesforce Id, or indexed field for %s", f.Name, o.Name)
	}
	j.ExternalIDField = f.Name
	return s.checkAssignmentRule(ctx, p, spec, j)
}

// validateQuery parses the SOQL and refuses what Bulk query does not run
// (D32-04), then checks the FROM object and the plain selected fields
// against p's describe. Deeper faults (relationship paths, filters) surface
// when the worker runs the query.
func (s *Service) validateQuery(ctx context.Context, p policy.Principal, spec JobSpec, j *Job) error {
	switch {
	case j.Operation == "":
		return invalidJob("InvalidJob : Operation not specified")
	case !queryOps[j.Operation]:
		return fault(http.StatusBadRequest, "INVALIDOPERATION", j.Operation+" is not a supported operation")
	case strings.TrimSpace(spec.Query) == "":
		return invalidJob("'query' not specified")
	}
	q, e := soql.Parse(spec.Query)
	if e != nil {
		return parseFault(spec.Query, e)
	}
	for _, item := range q.Select {
		if a, ok := item.(*soql.Aggregate); ok && a.Arg == nil && strings.EqualFold(a.Func, "count") {
			return apiError("COUNT not supported in Bulk Query")
		}
	}
	for _, item := range q.Select {
		if _, ok := item.(*soql.Aggregate); ok || len(q.GroupBy) > 0 {
			return apiError("Aggregate Relationships not supported in Bulk Query")
		}
	}
	for _, item := range q.Select {
		if _, ok := item.(*soql.SubQuery); ok {
			return apiError("Aggregate Relationships not supported in Bulk V2 Query with CSV content type")
		}
	}
	if q.Offset != nil {
		return apiError("SOQL OFFSET clause is not supported in Bulk Query")
	}
	o, e := s.Records.Describe(ctx, p, string(q.From))
	if errors.Is(e, ErrUnknownObject) {
		return apiError("%s", caret(spec.Query, fromOffset(spec.Query), fmt.Sprintf("sObject type '%s' is not supported. If you are attempting to use a custom object, be sure to append the '__c' after the entity name. Please reference your WSDL or the describe call for the appropriate names.", q.From)))
	} else if e != nil {
		return e
	}
	for _, item := range q.Select {
		ref, ok := item.(*soql.FieldRef)
		if !ok || len(ref.Path) != 1 {
			continue
		}
		if _, ok = field(o, ref.Path[0]); !ok {
			return apiError("%s", caret(spec.Query, ref.Pos.Offset, fmt.Sprintf("No such column '%s' on entity '%s'. If you are attempting to use a custom field, be sure to append the '__c' after the custom field name. Please reference your WSDL or the describe call for the appropriate names.", ref.Path[0], o.Name)))
		}
	}
	j.Object, j.Query = o.Name, spec.Query
	return nil
}

// parseFault: Salesforce names the offending token. The SOQL parser keeps
// input out of its messages, so the token is named only when it is the
// statement's first word (the observed bad-soql case); otherwise the
// parser's construct-only message follows the same prefix.
func parseFault(text string, e error) error {
	var ae *contract.APIError
	// Parse refuses oversized text unread; it is not read here either.
	if errors.As(e, &ae) && ae.Code == "QUERY_TOO_COMPLICATED" {
		return invalidJob("Query parsing error: %s", ae.Message)
	}
	if toks, lexErr := soql.Lex(text); lexErr == nil && len(toks) > 0 {
		t := toks[0]
		if (t.Kind == soql.Ident || t.Kind == soql.Keyword) && !strings.EqualFold(t.Text, "select") {
			return invalidJob("Query parsing error: unexpected token: '%s'", t.Text)
		}
	}
	if errors.As(e, &ae) {
		return invalidJob("Query parsing error: %s", ae.Message)
	}
	return e
}

// fromOffset finds the object name after the top-level FROM.
func fromOffset(text string) int {
	toks, e := soql.Lex(text)
	if e != nil {
		return 0
	}
	depth := 0
	for i, t := range toks {
		switch {
		case t.Kind == soql.LParen:
			depth++
		case t.Kind == soql.RParen:
			depth--
		case depth == 0 && t.Kind == soql.Keyword && strings.EqualFold(t.Text, "from") && i+1 < len(toks):
			return toks[i+1].Pos.Offset
		}
	}
	return 0
}

// caret formats Salesforce's positioned query error: the source line, a
// caret under the fault, then the row and column (1-based) and the message.
func caret(text string, offset int, msg string) string {
	if offset < 0 || offset > len(text) {
		offset = 0
	}
	start := strings.LastIndexByte(text[:offset], '\n') + 1
	end := strings.IndexByte(text[offset:], '\n')
	if end < 0 {
		end = len(text)
	} else {
		end += offset
	}
	row := strings.Count(text[:offset], "\n") + 1
	col := offset - start
	return fmt.Sprintf("\n%s\n%s^\nERROR at Row:%d:Column:%d\n%s", text[start:end], strings.Repeat(" ", col), row, col+1, msg)
}

func field(o metadata.Object, name string) (metadata.Field, bool) {
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return metadata.Field{}, false
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
