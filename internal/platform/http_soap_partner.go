package platform

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"salescompel/internal/mdapi"
	"salescompel/internal/records"
)

// The partner SOAP endpoint (D30-28) serves undelete, emptyRecycleBin,
// getDeleted and getUpdated, and nothing else.
const (
	soapPartnerPrefix = "/services/Soap/u/"
	soapPartnerLimit  = 1 << 20
	// D30-32: at most 200 ids per undelete or emptyRecycleBin call.
	soapMaxIDs = 200
)

const soapFaultNS = "urn:fault.partner.soap.sforce.com"

func soapEnvelope(body string) []byte {
	return []byte(xml.Header + `<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		"<soapenv:Body>" + body + "</soapenv:Body></soapenv:Envelope>")
}

func xmlText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// writePartnerFault writes an API fault: faultcode sf:<code> with the
// UnexpectedErrorFault detail, as the observed INVALID_SESSION_ID fault.
func writePartnerFault(w http.ResponseWriter, code, msg string) {
	fault := `<soapenv:Fault><faultcode>sf:` + xmlText(code) + `</faultcode><faultstring>` + xmlText(code+": "+msg) + `</faultstring><detail>` +
		`<sf:UnexpectedErrorFault xmlns:sf="` + soapFaultNS + `" xsi:type="sf:UnexpectedErrorFault"><sf:exceptionCode>` + xmlText(code) +
		`</sf:exceptionCode><sf:exceptionMessage>` + xmlText(msg) + `</sf:exceptionMessage></sf:UnexpectedErrorFault></detail></soapenv:Fault>`
	writeSOAPXML(w, soapEnvelope(fault))
}

// writeClientFault writes a plain soapenv:Client fault (unsupported
// operation, invalid XML).
func writeClientFault(w http.ResponseWriter, msg string) {
	writeSOAPXML(w, soapEnvelope(`<soapenv:Fault><faultcode>soapenv:Client</faultcode><faultstring>`+xmlText(msg)+`</faultstring></soapenv:Fault>`))
}

func writeSOAPXML(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write(b)
}

type partnerOperation func(ctx context.Context, s *Store, p Principal, n *mdapi.Node) (string, error)

var partnerOperations = map[string]partnerOperation{
	"undelete":        partnerUndelete,
	"emptyRecycleBin": partnerEmpty,
	"getDeleted":      partnerGetDeleted,
	"getUpdated":      partnerGetUpdated,
}

func servePartnerSOAP(s *Store, o Options, w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		method(w, r, "POST")
		return
	}
	if v := strings.TrimPrefix(strings.TrimLeft(r.URL.Path, "/"), strings.TrimPrefix(soapPartnerPrefix, "/")); v != "65.0" {
		writePartnerFault(w, "UNSUPPORTED_API_VERSION", "Unsupported API version: "+v)
		return
	}
	// The session is read from a bounded prefix; a request without one is
	// refused before the rest of the body is read.
	body := http.MaxBytesReader(w, r.Body, soapPartnerLimit)
	prefix, err := readSOAPPrefix(body)
	if err != nil {
		writeClientFault(w, "Content is not allowed in prolog.")
		return
	}
	invalidSession := func() {
		writePartnerFault(w, "INVALID_SESSION_ID", "Invalid Session ID found in SessionHeader: Illegal Session")
	}
	if t := bytes.TrimSpace(prefix); len(t) == 0 || t[0] != '<' {
		writeClientFault(w, "Content is not allowed in prolog.")
		return
	}
	session := soapSession(prefix)
	if session == "" {
		invalidSession()
		return
	}
	p, err := s.AuthenticateAt(r.Context(), session, o.now())
	if err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status == 401 {
			invalidSession()
		} else {
			writePartnerFault(w, "UNKNOWN_EXCEPTION", "Request failed")
		}
		return
	}
	if o.refuseUser(w, p, func(code, msg string) { writePartnerFault(w, code, msg) }) {
		return
	}
	if !scopeAllows(p, routeData) {
		invalidSession()
		return
	}
	// Before the charge, as on the REST routes.
	if e := requireAPIEnabled(p, r); e != nil {
		writePartnerFault(w, "API_CURRENTLY_DISABLED", "API is not enabled for this User")
		return
	}
	if refused := chargeRequests(r.Context(), s, p, w, 1); refused != nil {
		writePartnerFault(w, refused.Code, refused.Message)
		return
	}
	rest, err := io.ReadAll(body)
	if err != nil {
		writeClientFault(w, "Content is not allowed in prolog.")
		return
	}
	op, parsed, payload, err := mdapi.ParsePartnerEnvelope(append(prefix, rest...), soapPartnerLimit)
	if err != nil || strings.TrimSpace(parsed) != session {
		writeClientFault(w, "Content is not allowed in prolog.")
		return
	}
	handler := partnerOperations[op]
	if handler == nil {
		writeClientFault(w, "Operation "+op+" is not supported")
		return
	}
	out, err := handler(r.Context(), s, p, payload)
	var api *APIError
	switch {
	case errors.As(err, &api):
		writePartnerFault(w, api.Code, api.Message)
	case err != nil:
		writePartnerFault(w, "UNKNOWN_EXCEPTION", "Request failed")
	default:
		w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
		_, _ = w.Write(soapEnvelope("<" + op + `Response xmlns="` + mdapi.PartnerNS + `">` + out + "</" + op + "Response>"))
	}
}

// unknownType maps the NOT_FOUND of an unknown object to INVALID_TYPE. It is
// applied only to getUpdated and getDeleted, the one place NOT_FOUND means that.
func unknownType(err error) error {
	var api *APIError
	if errors.As(err, &api) && api.Code == "NOT_FOUND" {
		return invalid("INVALID_TYPE", "sObject type is not supported")
	}
	return err
}

func childValues(n *mdapi.Node, name string) []string {
	var out []string
	for _, c := range n.Children {
		if c.Name == name {
			out = append(out, strings.TrimSpace(c.Text))
		}
	}
	return out
}

func partnerIDs(n *mdapi.Node) ([]string, error) {
	ids := childValues(n, "ids")
	if len(ids) > soapMaxIDs {
		return nil, invalid("LIMIT_EXCEEDED", "Too many ids: at most 200 are allowed per call")
	}
	return ids, nil
}

// binResultsXML writes one result per id, in request order: errors before id
// and success (D30-29, D30-32).
func binResultsXML(results []records.BinResult) string {
	var b strings.Builder
	for _, r := range results {
		b.WriteString("<result>")
		if r.Err != nil {
			b.WriteString("<errors><message>" + xmlText(r.Err.Message) + "</message><statusCode>" + xmlText(r.Err.Code) + "</statusCode></errors>")
		}
		b.WriteString("<id>" + xmlText(r.ID) + "</id><success>")
		if r.Success {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
		b.WriteString("</success></result>")
	}
	return b.String()
}

func partnerBin(ctx context.Context, s *Store, p Principal, n *mdapi.Node, run func(*records.Tx, context.Context, []string) ([]records.BinResult, error)) (string, error) {
	ids, err := partnerIDs(n)
	if err != nil {
		return "", err
	}
	var results []records.BinResult
	err = s.changes(ctx, p, func(t *records.Tx) (e error) { results, e = run(t, ctx, ids); return })
	if err != nil {
		return "", err
	}
	return binResultsXML(results), nil
}

func partnerUndelete(ctx context.Context, s *Store, p Principal, n *mdapi.Node) (string, error) {
	return partnerBin(ctx, s, p, n, func(t *records.Tx, c context.Context, ids []string) ([]records.BinResult, error) {
		return t.UndeleteUnit(c, ids)
	})
}

func partnerEmpty(ctx context.Context, s *Store, p Principal, n *mdapi.Node) (string, error) {
	return partnerBin(ctx, s, p, n, func(t *records.Tx, c context.Context, ids []string) ([]records.BinResult, error) {
		return t.EmptyRecycleBin(c, ids)
	})
}

// partnerRange reads sObjectType, startDate and endDate.
func partnerRange(n *mdapi.Node) (object string, start, end time.Time, err error) {
	has := map[string]string{}
	for _, name := range []string{"startDate", "endDate"} {
		if v := childValues(n, name); len(v) > 0 {
			has[name] = v[0]
		}
	}
	if v := childValues(n, "sObjectType"); len(v) > 0 {
		object = v[0]
	}
	start, end, err = parseChangeRange(has["startDate"], has["endDate"], func(name string) bool { _, ok := has[name+"Date"]; return ok })
	return
}

func partnerGetUpdated(ctx context.Context, s *Store, p Principal, n *mdapi.Node) (string, error) {
	object, start, end, err := partnerRange(n)
	if err != nil {
		return "", err
	}
	var ids []string
	var latest time.Time
	if err = s.changes(ctx, p, func(t *records.Tx) (e error) { ids, latest, e = t.Updated(ctx, object, start, end); return }); err != nil {
		return "", unknownType(err)
	}
	var b strings.Builder
	b.WriteString("<result>")
	for _, id := range ids {
		b.WriteString("<ids>" + xmlText(id) + "</ids>")
	}
	b.WriteString("<latestDateCovered>" + soapTime(latest) + "</latestDateCovered></result>")
	return b.String(), nil
}

func partnerGetDeleted(ctx context.Context, s *Store, p Principal, n *mdapi.Node) (string, error) {
	object, start, end, err := partnerRange(n)
	if err != nil {
		return "", err
	}
	var list []records.DeletedRecord
	var earliest, latest time.Time
	if err = s.changes(ctx, p, func(t *records.Tx) (e error) { list, earliest, latest, e = t.Deleted(ctx, object, start, end); return }); err != nil {
		return "", unknownType(err)
	}
	var b strings.Builder
	b.WriteString("<result>")
	for _, d := range list {
		b.WriteString("<deletedRecords><deletedDate>" + soapTime(d.DeletedDate) + "</deletedDate><id>" + xmlText(d.ID) + "</id></deletedRecords>")
	}
	b.WriteString("<earliestDateAvailable>" + soapTime(earliest) + "</earliestDateAvailable><latestDateCovered>" + soapTime(latest) + "</latestDateCovered></result>")
	return b.String(), nil
}
