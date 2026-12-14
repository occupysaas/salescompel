package platform

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// soapBodyLimit allows for base64 padding and 64 KiB of surrounding XML.
func soapBodyLimit() int64 { return ((mdapi.DefaultLimits.Compressed+2)/3)*4 + 64*1024 }

// restBodyLimit covers the zip part plus the JSON part and multipart framing.
func restBodyLimit() int64 { return mdapi.DefaultLimits.Compressed + 1<<20 }

const soapPrefix = "/services/Soap/m/"

func writeFault(w http.ResponseWriter, code, msg string) {
	w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write(mdapi.Fault(code, msg))
}

// metadataAccess is the Metadata API gate shared by SOAP and REST.
func metadataAccess(p Principal) bool {
	sys := p.Perms.System()
	return sys.ModifyAllData && sys.APIEnabled
}

// inMetadataTx runs fn on the records pool in the caller's tenant transaction.
// The server only inserts jobs and reads status; the worker applies them.
func inMetadataTx(ctx context.Context, s *Store, p Principal, fn func(metadeploy.Querier) error) error {
	execution, e := policy.ForAPI(p, "65.0")
	if e != nil {
		return e
	}
	return records.WithTenantTx(ctx, s.pool, execution, func(tx pgx.Tx) error { return fn(tx) })
}

func serveSOAP(s *Store, o Options, w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		method(w, r, "POST")
		return
	}
	if v := strings.TrimPrefix(strings.TrimLeft(r.URL.Path, "/"), strings.TrimPrefix(soapPrefix, "/")); v != "65.0" {
		writeFault(w, "sf:UNSUPPORTED_API_VERSION", "Unsupported API version: "+v)
		return
	}
	// Authenticate from a bounded prefix before the rest of the body is read
	// or parsed, so a request without a session costs at most the prefix.
	body := http.MaxBytesReader(w, r.Body, soapBodyLimit())
	prefix, err := readSOAPPrefix(body)
	if err != nil {
		writeFault(w, "sf:INVALID_XML", "Malformed request")
		return
	}
	invalidSession := func() {
		writeFault(w, "sf:INVALID_SESSION_ID", "Invalid Session ID found in SessionHeader: Illegal Session")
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
			writeFault(w, "sf:UNKNOWN_EXCEPTION", "Request failed")
		}
		return
	}
	if o.refuseUser(w, p, func(code, msg string) { writeFault(w, "sf:"+code, msg) }) {
		return
	}
	if !scopeAllows(p, routeData) {
		invalidSession()
		return
	}
	// API Enabled comes before the charge, as on the REST routes: a user
	// without API access can't use up the tenant's allowance. The rest of
	// the access check stays behind it, so a user with API access is counted.
	if !p.Perms.System().APIEnabled {
		writeFault(w, "sf:INSUFFICIENT_ACCESS", "Insufficient access to the Metadata API")
		return
	}
	if refused := chargeRequests(r.Context(), s, p, w, 1); refused != nil {
		writeFault(w, "sf:"+refused.Code, refused.Message)
		return
	}
	if !metadataAccess(p) {
		writeFault(w, "sf:INSUFFICIENT_ACCESS", "Insufficient access to the Metadata API")
		return
	}
	rest, err := io.ReadAll(body)
	if err != nil {
		writeFault(w, "sf:INVALID_XML", "Malformed request")
		return
	}
	op, parsed, payload, err := mdapi.ParseEnvelope(append(prefix, rest...))
	if err != nil || strings.TrimSpace(parsed) != session {
		writeFault(w, "sf:INVALID_XML", "Malformed request")
		return
	}
	handler := soapOperations[op]
	if handler == nil {
		writeFault(w, "sf:UNKNOWN_EXCEPTION", "Operation "+op+" is not supported by SalesCompel")
		return
	}
	var out []byte
	err = inMetadataTx(r.Context(), s, p, func(q metadeploy.Querier) (e error) {
		out, e = handler(r.Context(), q, p, payload)
		return e
	})
	var bad soapFault
	switch {
	case errors.As(err, &bad):
		writeFault(w, bad.code, bad.msg)
	case errors.Is(err, metadeploy.ErrNotFound):
		writeFault(w, "sf:INVALID_ID_FIELD", "Invalid id: "+payload.Value("asyncProcessId"))
	case err != nil:
		writeFault(w, "sf:UNKNOWN_EXCEPTION", "Request failed")
	default:
		w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
		_, _ = w.Write(mdapi.Response(op, out))
	}
}

type soapFault struct{ code, msg string }

func (f soapFault) Error() string { return f.msg }

var malformed = soapFault{"sf:INVALID_XML", "Malformed request"}

type soapOperation func(context.Context, metadeploy.Querier, Principal, *mdapi.Node) ([]byte, error)

var soapOperations = map[string]soapOperation{
	"describeMetadata":    soapDescribe,
	"listMetadata":        soapList,
	"deploy":              soapDeploy,
	"checkDeployStatus":   soapCheckDeploy,
	"retrieve":            soapRetrieve,
	"checkRetrieveStatus": soapCheckRetrieve,
}

func encodeResult(v any, name string) ([]byte, error) {
	var b bytes.Buffer
	e := xml.NewEncoder(&b)
	if err := e.EncodeElement(v, xml.StartElement{Name: xml.Name{Local: name}}); err != nil {
		return nil, err
	}
	return b.Bytes(), e.Flush()
}

func soapDescribe(ctx context.Context, q metadeploy.Querier, p Principal, _ *mdapi.Node) ([]byte, error) {
	res, e := metadeploy.DescribeMetadata(ctx, q, p.Tenant)
	if e != nil {
		return nil, e
	}
	return encodeResult(res, "result")
}

func soapList(ctx context.Context, q metadeploy.Querier, p Principal, n *mdapi.Node) ([]byte, error) {
	var qs []mdapi.ListQuery
	for _, c := range n.Children {
		if c.Name == "queries" {
			qs = append(qs, mdapi.ListQuery{Folder: c.Value("folder"), Type: c.Value("type")})
		}
	}
	res, e := metadeploy.ListMetadata(ctx, q, p.Tenant, qs)
	if e != nil {
		return nil, e
	}
	var out []byte
	for _, f := range res {
		b, e := encodeResult(f, "result")
		if e != nil {
			return nil, e
		}
		out = append(out, b...)
	}
	return out, nil
}

func queued(id string) []byte {
	return []byte("<result><done>false</done><id>" + id + "</id><state>Queued</state></result>")
}

func boolValue(n *mdapi.Node, name string) bool { return strings.TrimSpace(n.Value(name)) == "true" }

func deployOptions(n *mdapi.Node) mdapi.DeployOptions {
	if n == nil {
		return mdapi.DeployOptions{}
	}
	o := mdapi.DeployOptions{AllowMissingFiles: boolValue(n, "allowMissingFiles"), AutoUpdatePackage: boolValue(n, "autoUpdatePackage"),
		CheckOnly: boolValue(n, "checkOnly"), IgnoreWarnings: boolValue(n, "ignoreWarnings"), PerformRetrieve: boolValue(n, "performRetrieve"),
		PurgeOnDelete: boolValue(n, "purgeOnDelete"), RollbackOnError: boolValue(n, "rollbackOnError"), SinglePackage: boolValue(n, "singlePackage"),
		TestLevel: n.Value("testLevel")}
	for _, c := range n.Children {
		if c.Name == "runTests" {
			o.RunTests = append(o.RunTests, c.Text)
		}
	}
	return o
}

// either returns the first present child, or nil.
func either(n *mdapi.Node, names ...string) *mdapi.Node {
	for _, name := range names {
		if c := n.Child(name); c != nil {
			return c
		}
	}
	return nil
}

func soapDeploy(ctx context.Context, q metadeploy.Querier, p Principal, n *mdapi.Node) ([]byte, error) {
	// The CLI sends zipFile and deployOptions, jsforce sends ZipFile and DeployOptions.
	encoded := ""
	if z := either(n, "zipFile", "ZipFile"); z != nil {
		encoded = strings.TrimSpace(z.Text)
	}
	zip, e := base64.StdEncoding.DecodeString(encoded)
	if e != nil || len(zip) == 0 {
		return nil, malformed
	}
	id, e := metadeploy.StartDeploy(ctx, q, p.Tenant, p.User, zip, deployOptions(either(n, "DeployOptions", "deployOptions")))
	if e != nil {
		return nil, e
	}
	return queued(id), nil
}

func soapCheckDeploy(ctx context.Context, q metadeploy.Querier, p Principal, n *mdapi.Node) ([]byte, error) {
	details := boolValue(n, "includeDetails")
	r, e := metadeploy.DeployStatus(ctx, q, p.Tenant, n.Value("asyncProcessId"), details)
	if e != nil {
		return nil, e
	}
	return r.SOAP(details), nil
}

func packageOf(n *mdapi.Node) mdapi.Package {
	p := mdapi.Package{Version: n.Value("version")}
	for _, c := range n.Children {
		if c.Name != "types" {
			continue
		}
		t := mdapi.PackageType{Name: c.Value("name")}
		for _, m := range c.Children {
			if m.Name == "members" {
				t.Members = append(t.Members, m.Text)
			}
		}
		p.Types = append(p.Types, t)
	}
	return p
}

func soapRetrieve(ctx context.Context, q metadeploy.Querier, p Principal, n *mdapi.Node) ([]byte, error) {
	rq := either(n, "request", "retrieveRequest")
	if rq == nil {
		return nil, malformed
	}
	req := mdapi.RetrieveRequest{APIVersion: rq.Value("apiVersion"), SinglePackage: boolValue(rq, "singlePackage")}
	for _, c := range rq.Children {
		switch c.Name {
		case "packageNames":
			req.PackageNames = append(req.PackageNames, c.Text)
		case "specificFiles":
			req.SpecificFiles = append(req.SpecificFiles, c.Text)
		case "unpackaged":
			req.Unpackaged = packageOf(c)
		}
	}
	id, e := metadeploy.StartRetrieve(ctx, q, p.Tenant, p.User, req)
	if e != nil {
		return nil, e
	}
	return queued(id), nil
}

// includeZip is true unless the request says false: neither the CLI nor
// jsforce sends it, and the documented default returns the zip.
func includeZip(n *mdapi.Node) bool { return strings.TrimSpace(n.Value("includeZip")) != "false" }

func soapCheckRetrieve(ctx context.Context, q metadeploy.Querier, p Principal, n *mdapi.Node) ([]byte, error) {
	r, e := metadeploy.RetrieveStatus(ctx, q, p.Tenant, n.Value("asyncProcessId"), includeZip(n))
	if e != nil {
		return nil, e
	}
	return encodeResult(r, "result")
}
