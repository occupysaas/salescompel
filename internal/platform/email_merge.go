package platform

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"salescompel/internal/emailtemplate"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
	soqleng "salescompel/internal/soql"
)

// mergedSubjectMax is the longest merged subject; the rest is cut (D79-04).
const mergedSubjectMax = 230

// mergedValuesMax bounds the bytes of all values merged into one email: a
// template can repeat a long field thousands of times.
const mergedValuesMax = 5 << 20

var (
	errMergeCrossReference = &actionError{"INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"}
	errVisualforceTemplate = &actionError{"INVALID_INPUT", "Visualforce email templates aren't supported."}
	errMergedTooLarge      = &actionError{"INVALID_INPUT", "The merged email is too large."}
	errLightningTemplate   = &actionError{"INVALID_INPUT", "Lightning email templates aren't supported yet."}
)

// mergedEmail is a template merged for one send: HTML is empty for a text
// template (D79-05).
type mergedEmail struct{ Subject, Text, HTML string }

// mergeSource is one record whose fields a template reads: its object, its
// ID ("" when it has none) and the readable fields the tokens name.
type mergeSource struct {
	object, id string
	fields     []string
	row        map[string]any
}

// mergeTemplate merges templateID for recipientID and relatedID (either may
// be "") inside the caller's records transaction. Every read runs as p
// through SOQL the server builds from catalog names, so field-level
// security and sharing decide what merges (D79-03). A template p can't read
// or that is inactive answers as a missing one (D79-06).
func (s *Store) mergeTemplate(ctx context.Context, p Principal, templateID, recipientID, relatedID string) (mergedEmail, *actionError) {
	tx := s.recordTx(p)
	tpl, err := readTemplate(ctx, tx, templateID)
	if err != nil {
		return mergedEmail{}, asActionError(err)
	}
	if tpl == nil || tpl["IsActive"] != true {
		return mergedEmail{}, &actionError{"INVALID_INPUT", "email template id not found: " + templateID}
	}
	if tpl["TemplateType"] == "visualforce" {
		return mergedEmail{}, errVisualforceTemplate
	}
	if ui, _ := tpl["UiType"].(string); ui == "SFX" || ui == "SFX_Sample" {
		return mergedEmail{}, errLightningTemplate
	}
	subject, _ := tpl["Subject"].(string)
	body, _ := tpl["Body"].(string)
	htmlValue, _ := tpl["HtmlValue"].(string)
	textSource := body
	if textSource == "" {
		textSource = stripTags(htmlValue)
	}
	htmlSource := ""
	if tpl["TemplateType"] != "text" {
		htmlSource = htmlValue
	}
	m := &merger{p: p, tx: tx, sources: map[string]*mergeSource{}}
	if err := m.plan(recipientID, relatedID, subject, textSource, htmlSource); err != nil {
		return mergedEmail{}, asActionError(err)
	}
	if err := m.read(ctx); err != nil {
		return mergedEmail{}, asActionError(err)
	}
	out := mergedEmail{
		Subject: emailtemplate.SubjectSafe(emailtemplate.Merge(subject, m.value, nil)),
		Text:    emailtemplate.Merge(textSource, m.value, nil),
	}
	if htmlSource != "" {
		out.HTML = emailtemplate.MergeHTML(htmlSource, m.value)
	}
	if m.merged > mergedValuesMax {
		return mergedEmail{}, errMergedTooLarge
	}
	if utf8.RuneCountInString(out.Subject) > mergedSubjectMax {
		out.Subject = string([]rune(out.Subject)[:mergedSubjectMax])
	}
	return out, nil
}

// readTemplate is the template's row as p reads it through SOQL (D79-08),
// nil for a malformed, missing, other-tenant or hidden ID.
func readTemplate(ctx context.Context, tx *records.Tx, id string) (map[string]any, error) {
	n, err := recordid.Normalize("00X", id)
	if err != nil {
		return nil, nil
	}
	res, err := tx.Query(ctx, "SELECT Id, TemplateType, UiType, IsActive, Subject, Body, HtmlValue FROM EmailTemplate WHERE Id = '"+n+"'", soqleng.Options{})
	if err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status < 500 {
			return nil, nil
		}
		return nil, err
	}
	if len(res.Records) != 1 {
		return nil, nil
	}
	return res.Records[0], nil
}

// merger resolves the tokens of one template to source records and reads
// each record once.
type merger struct {
	p                  Principal
	tx                 *records.Tx
	recipient, related *mergeSource
	// sources holds every record to read by lower-cased object name; a
	// parent's entry gets its ID from its child's lookup after the child
	// is read.
	sources map[string]*mergeSource
	parents []mergeParent
	merged  int // bytes of the values merged so far
}

// mergeParent is a parent source and the child lookups that may name it,
// the recipient's first: the first with a value gives the parent's ID.
type mergeParent struct {
	parent *mergeSource
	via    []mergeLink
}

// mergeLink is one child record's lookup field.
type mergeLink struct {
	child  *mergeSource
	lookup string
}

// plan checks the recipient and related IDs and collects, per source
// record, the readable catalog fields the tokens name (D79-02).
func (m *merger) plan(recipientID, relatedID string, texts ...string) error {
	var err error
	if m.recipient, err = m.record(recipientID); err != nil {
		return err
	}
	if m.related, err = m.record(relatedID); err != nil {
		return err
	}
	if m.recipient != nil && m.related != nil && strings.EqualFold(m.recipient.object, m.related.object) {
		m.related = &mergeSource{object: m.related.object, id: m.related.id}
	}
	for _, text := range texts {
		for _, t := range emailtemplate.Tokens(text) {
			src, field := m.resolve(t)
			if src != nil && !slices.Contains(src.fields, field) {
				src.fields = append(src.fields, field)
			}
		}
	}
	return nil
}

// record is the source for a recipient or related ID. A malformed ID or one
// of no known object refuses; whether p reads the record is checked when
// it is read.
func (m *merger) record(id string) (*mergeSource, error) {
	if id == "" {
		return nil, nil
	}
	object, ok := objectOf(m.p, id)
	n, err := recordid.Normalize("", id)
	if err != nil || !ok {
		return nil, errMergeCrossReference
	}
	src := &mergeSource{object: object, id: n}
	if object != "User" {
		// User always names the sender (D79-02), so a User recipient or
		// related record never stands in for it.
		m.sources[strings.ToLower(object)] = src
	}
	return src, nil
}

// resolve names the source record and the catalog field of t, or nil when
// t merges blank: an unknown object or field, Organization, a field p
// can't read, a compound field, or an object with no source (D79-02,
// D79-03, G79-08).
func (m *merger) resolve(t emailtemplate.Token) (*mergeSource, string) {
	if t.Field == "" {
		return nil, ""
	}
	o, err := m.p.Catalog.Object(t.Object)
	if err != nil || o.Name == "Organization" {
		return nil, ""
	}
	f, err := m.p.Catalog.Field(o.Name, t.Field)
	if err != nil || f.Compound() || !m.p.Perms.FieldRead(o.Name, f) {
		return nil, ""
	}
	switch {
	case o.Name == "User":
		return m.source(o.Name, m.p.User), f.Name
	case m.recipient != nil && o.Name == m.recipient.object:
		return m.recipient, f.Name
	case m.related != nil && o.Name == m.related.object:
		return m.related, f.Name
	}
	if src := m.parent(o.Name); src != nil {
		return src, f.Name
	}
	return nil, ""
}

// source is the entry for object, made with id when it is new.
func (m *merger) source(object, id string) *mergeSource {
	key := strings.ToLower(object)
	if src, ok := m.sources[key]; ok {
		return src
	}
	src := &mergeSource{object: object, id: id}
	m.sources[key] = src
	return src
}

// parent is the source for object reached through one lookup of the
// recipient, else of the related record. A lookup that p can't read ends
// the search, so the token merges blank rather than from another record.
func (m *merger) parent(object string) *mergeSource {
	for _, pr := range m.parents {
		if pr.parent.object == object {
			return pr.parent
		}
	}
	var via []mergeLink
	for _, child := range []*mergeSource{m.recipient, m.related} {
		if child == nil {
			continue
		}
		lookup, ok := lookupTo(m.p.Catalog, child.object, object)
		if !ok {
			continue
		}
		f, err := m.p.Catalog.Field(child.object, lookup)
		if err != nil || !m.p.Perms.FieldRead(child.object, f) {
			break
		}
		if !slices.Contains(child.fields, lookup) {
			child.fields = append(child.fields, lookup)
		}
		via = append(via, mergeLink{child, lookup})
	}
	if len(via) == 0 {
		return nil
	}
	src := &mergeSource{object: object}
	m.parents = append(m.parents, mergeParent{src, via})
	return src
}

// lookupTo names child's one lookup field to parent, or the standard
// <Parent>Id field when there are several (D79-02).
func lookupTo(catalog *metadata.Snapshot, child, parent string) (string, bool) {
	o, err := catalog.Object(child)
	if err != nil {
		return "", false
	}
	var found []string
	for _, f := range o.Fields {
		if slices.ContainsFunc(f.ReferenceTo, func(r string) bool { return strings.EqualFold(r, parent) }) {
			found = append(found, f.Name)
		}
	}
	switch {
	case len(found) == 1:
		return found[0], true
	case slices.Contains(found, parent+"Id"):
		return parent + "Id", true
	}
	return "", false
}

// read queries the recipient and related records, which must exist for p,
// then the User row, then each parent through its child's lookup value; a
// parent that is null or that p can't read stays without a row.
func (m *merger) read(ctx context.Context) error {
	for _, src := range []*mergeSource{m.recipient, m.related} {
		if src == nil {
			continue
		}
		row, err := m.query(ctx, src)
		if err != nil {
			return err
		}
		if row == nil {
			return errMergeCrossReference
		}
		src.row = row
	}
	if user, ok := m.sources["user"]; ok && user != m.recipient && user != m.related {
		row, err := m.query(ctx, user)
		if err != nil {
			return err
		}
		user.row = row
	}
	for _, pr := range m.parents {
		for _, link := range pr.via {
			if pr.parent.id, _ = link.child.row[link.lookup].(string); pr.parent.id != "" {
				break
			}
		}
		if pr.parent.id == "" {
			continue
		}
		row, err := m.query(ctx, pr.parent)
		if err != nil {
			return err
		}
		pr.parent.row = row
	}
	return nil
}

// query reads src's fields as p; nil when p can't read the record.
func (m *merger) query(ctx context.Context, src *mergeSource) (map[string]any, error) {
	id, err := recordid.Normalize("", src.id)
	if err != nil {
		return nil, nil
	}
	fields := []string{"Id"}
	for _, f := range src.fields {
		if !strings.EqualFold(f, "Id") {
			fields = append(fields, f)
		}
	}
	res, err := m.tx.Query(ctx, "SELECT "+strings.Join(fields, ", ")+" FROM "+src.object+" WHERE Id = '"+id+"'", soqleng.Options{})
	if err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status < 500 {
			return nil, nil
		}
		return nil, err
	}
	if len(res.Records) != 1 {
		return nil, nil
	}
	return res.Records[0], nil
}

// value is t's merged value, "" when it has none (D79-04) or when the values
// so far exceed mergedValuesMax, which refuses the send.
func (m *merger) value(t emailtemplate.Token) string {
	src, field := m.resolve(t)
	if src == nil || src.row == nil {
		return ""
	}
	v := formatMergeValue(src.row[field])
	if (field == "CreatedDate" || field == "LastModifiedDate") && len(v) >= 10 {
		v = v[:10]
	}
	if m.merged += len(v); m.merged > mergedValuesMax {
		return ""
	}
	return v
}

// formatMergeValue is v as the REST API writes it: text as is, numbers
// plain, checkboxes true or false, null and nested values blank.
func formatMergeValue(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case interface{ String() string }:
		return v.String()
	}
	return ""
}
