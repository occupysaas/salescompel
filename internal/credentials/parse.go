package credentials

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"salescompel/internal/formula"
	"salescompel/internal/mdapi"
)

// Parsing follows the spec's "Metadata" section and D104-16 to D104-20. A
// refusal is a *Refusal whose message names the element (D104-09) and never
// quotes a password, a URL or a parameter value; a refused header formula
// may name an identifier or function it uses, never a string literal. The
// stripped node is what may be stored as the remainder: the root with the
// elements this package doesn't know. Known elements are in the model; a password is only in the
// returned secrets.

var nameRule = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// checkName applies the Named Credential naming rule (S6) to a credential
// name: letters, digits and underscores, starting with a letter, with no
// trailing or double underscore.
func checkName(what, name string) *Refusal {
	if !nameRule.MatchString(name) || strings.Contains(name, "__") || strings.HasSuffix(name, "_") || len(name) > 255 {
		return refuse(fmt.Sprintf("Invalid %s name %q: use letters, digits and single underscores, starting with a letter and not ending with an underscore", what, name))
	}
	return nil
}

// legacyOnly are the Named Credential fields valid only for a Legacy one
// that this plan keeps (D104-19).
var legacyOnly = []string{"endpoint", "principalType", "protocol", "username", "password"}

// refusedLegacyField reports a legacy field this plan refuses: the oauth*,
// auth*, jwt*, aws* and certificate fields and outboundNetworkConnection (S1).
func refusedLegacyField(name string) bool {
	lower := foldKey(name)
	switch lower {
	case "certificate", "outboundnetworkconnection":
		return true
	}
	return strings.HasPrefix(lower, "auth") || strings.HasPrefix(lower, "oauth") || strings.HasPrefix(lower, "jwt") || strings.HasPrefix(lower, "aws")
}

// checkKept refuses an element that would be kept in the remainder but is
// a known or refused element under another spelling, or anything whose name
// may carry a secret (secretName: password, token or secret), at any depth
// or in an attribute (D104-43), or any text or attribute value that is a URL
// with a user name, a query or a fragment, or holds "://" and is not one
// URL (secretURL). The remainder is stored and retrieved as it is, and
// retrieve strips the same names and URL parts; other values are kept.
func checkKept(c *mdapi.Node, known func(lower string) bool) *Refusal {
	if lower := foldKey(c.Name); known(lower) || secretName(lower) {
		return refuse("Unsupported field: " + c.Name)
	}
	return checkNoSecret(c)
}

func checkNoSecret(n *mdapi.Node) *Refusal {
	if secretName(n.Name) {
		return refuse("Unsupported field: " + n.Name)
	}
	if secretURL(n.Text) {
		return refusedKeptURL(n.Name)
	}
	if r := checkKeptAttrs(n.Attr); r != nil {
		return r
	}
	for _, c := range n.Children {
		if r := checkNoSecret(c); r != nil {
			return r
		}
	}
	return nil
}

// checkKeptAttrs refuses an attribute kept in the remainder whose name may
// carry a secret or whose value is a URL secretURL counts.
func checkKeptAttrs(attrs []xml.Attr) *Refusal {
	for _, a := range attrs {
		if secretName(a.Name.Local) {
			return refuse("Unsupported attribute: " + a.Name.Local)
		}
		if secretURL(a.Value) {
			return refusedKeptURL(a.Name.Local)
		}
	}
	return nil
}

// refusedKeptURL names the element or attribute, never the URL. The
// conversion of rows stored before Plan 104 keeps such a row blanked when
// it stays refused, and by design drops and names one that blanking would
// make accepted (text with :// that is not one URL becomes ""): the
// conversion's rule for a file it can't keep (metadeploy keepOrDrop).
func refusedKeptURL(name string) *Refusal {
	return refuse(fmt.Sprintf("Invalid %s: a URL with a user name or password, a query or a fragment, or text with :// that is not one URL, is not supported", name))
}

// namedKnown reports a Named Credential element this package reads or
// refuses, in lower case.
func namedKnown(lower string) bool {
	switch lower {
	case "label", "description", "namedcredentialtype", "calloutstatus", "generateauthorizationheader",
		"allowmergefieldsinheader", "allowmergefieldsinbody", "namedcredentialparameters",
		"endpoint", "principaltype", "protocol", "username", "password":
		return true
	}
	return refusedLegacyField(lower)
}

// fields collects a node's scalar children by name, refusing a repeated one.
type fields map[string]string

func (f fields) add(c *mdapi.Node, where string) *Refusal {
	if _, ok := f[c.Name]; ok {
		return refuse(fmt.Sprintf("Duplicate element %s%s", c.Name, where))
	}
	if len(c.Children) > 0 {
		return refuse(fmt.Sprintf("Element %s%s must hold text only", c.Name, where))
	}
	f[c.Name] = c.Text
	return nil
}

func (f fields) trimmed(name string) string { return strings.TrimSpace(f[name]) }

func (f fields) boolean(name string, def bool) (bool, *Refusal) {
	v, ok := f[name]
	if !ok {
		return def, nil
	}
	switch strings.TrimSpace(v) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, refuse(fmt.Sprintf("Invalid %s: use true or false", name))
}

// sequence reads sequenceNumber, or def when it is absent.
func (f fields) sequence(def int, where string) (int, *Refusal) {
	v, ok := f["sequenceNumber"]
	if !ok {
		return def, nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 32)
	if err != nil {
		return 0, refuse("Invalid sequenceNumber" + where + ": use a whole number")
	}
	return int(n), nil
}

// label reads the required label.
func (f fields) label() (string, *Refusal) {
	label := f.trimmed("label")
	if label == "" {
		return "", refuse("Required field label is missing")
	}
	if len([]rune(label)) > 255 {
		return "", refuse("label is longer than 255 characters")
	}
	return label, nil
}

// checkURL checks a credential URL (S6): https (or http where allowed),
// a host, no user name, query or fragment. The message names the field,
// never the URL.
func checkURL(field, raw string, allowHTTP bool) *Refusal {
	u, err := url.Parse(strings.TrimSpace(raw))
	switch {
	case err != nil || u.Opaque != "" || u.Host == "" || u.Hostname() == "":
		return refuse(fmt.Sprintf("Invalid %s: use an absolute https:// URL with a host", field))
	case u.Scheme != "https" && !(allowHTTP && u.Scheme == "http"):
		if allowHTTP {
			return refuse(fmt.Sprintf("Invalid %s: use https:// or http://", field))
		}
		return refuse(fmt.Sprintf("Invalid %s: use https://", field))
	case u.User != nil:
		return refuse(fmt.Sprintf("Invalid %s: a user name or password in the URL is not supported", field))
	case u.RawQuery != "" || u.ForceQuery:
		return refuse(fmt.Sprintf("Invalid %s: a query string is not supported", field))
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return refuse(fmt.Sprintf("Invalid %s: a fragment is not supported", field))
	}
	return nil
}

// forbiddenHeaders are the names refused in any credential header (D104-33);
// a Proxy- prefix is refused as well.
var forbiddenHeaders = map[string]bool{"host": true, "content-length": true, "transfer-encoding": true, "connection": true, "te": true, "upgrade": true}

func isTokenChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
}

// checkHeader checks a header's name and value and returns the checked
// value. The name is an HTTP token (RFC 9110) and not one of the forbidden
// names; the value is a header formula without a line break or NUL.
func checkHeader(kind, name, value string) (*formula.HeaderValue, *Refusal) {
	if name == "" {
		return nil, refuse(kind + " parameterName is required")
	}
	if len(name) > 255 {
		return nil, refuse(kind + " name is longer than 255 characters")
	}
	for i := 0; i < len(name); i++ {
		if !isTokenChar(name[i]) {
			return nil, refuse(fmt.Sprintf("Invalid %s name %q: use letters, digits and !#$%%&'*+-.^_`|~", kind, name))
		}
	}
	lower := strings.ToLower(name)
	if forbiddenHeaders[lower] || strings.HasPrefix(lower, "proxy-") {
		return nil, refuse(fmt.Sprintf("Header %s can't be set by a credential", name))
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return nil, refuse(fmt.Sprintf("Header %s: a line break or NUL is not allowed in its value", name))
	}
	checked, problems := formula.CheckHeader(value)
	if len(problems) > 0 {
		p := problems[0]
		msg := p.Message
		if p.Code == formula.CodeSyntax {
			// A syntax error can quote a token of the value; say only where.
			msg = "Syntax error in the header formula"
		}
		return nil, refuse(fmt.Sprintf("Header %s: %s (line %d, column %d)", name, msg, p.Pos.Line, p.Pos.Col))
	}
	return checked, nil
}

// ParseNamedCredential parses a NamedCredential file named name.
func ParseNamedCredential(name string, root *mdapi.Node) (*NamedCredential, []Secret, *mdapi.Node, error) {
	if root == nil || root.Name != "NamedCredential" {
		return nil, nil, nil, refuse("The file's root element must be NamedCredential")
	}
	if r := checkName("Named Credential", name); r != nil {
		return nil, nil, nil, r
	}
	stripped := &mdapi.Node{Name: root.Name, Attr: root.Attr}
	f := fields{}
	var params []*mdapi.Node
	for _, c := range root.Children {
		switch {
		case c.Name == "namedCredentialParameters":
			params = append(params, c)
		case refusedLegacyField(c.Name):
			return nil, nil, nil, refuse("Unsupported field: " + c.Name)
		case c.Name == "label" || c.Name == "description" || c.Name == "namedCredentialType" || c.Name == "calloutStatus" ||
			c.Name == "generateAuthorizationHeader" || c.Name == "allowMergeFieldsInHeader" || c.Name == "allowMergeFieldsInBody" ||
			isLegacyOnly(c.Name):
			if r := f.add(c, ""); r != nil {
				return nil, nil, nil, r
			}
		default:
			if r := checkKept(c, namedKnown); r != nil {
				return nil, nil, nil, r
			}
			stripped.Children = append(stripped.Children, c)
		}
	}
	if r := checkKeptAttrs(root.Attr); r != nil {
		return nil, nil, nil, r
	}
	nc := &NamedCredential{Name: name, Description: f["description"]}
	var r *Refusal
	if nc.Label, r = f.label(); r != nil {
		return nil, nil, nil, r
	}
	// A file without namedCredentialType is from before API 56.0, when every
	// Named Credential was what is now Legacy (assumed).
	switch nc.Kind = f.trimmed("namedCredentialType"); nc.Kind {
	case "":
		nc.Kind = Legacy
	case SecuredEndpoint, Legacy:
	default:
		return nil, nil, nil, refuse("Unsupported namedCredentialType: " + nc.Kind)
	}
	switch nc.CalloutStatus = f.trimmed("calloutStatus"); nc.CalloutStatus {
	case "":
		nc.CalloutStatus = "Enabled"
	case "Enabled", "Disabled":
	default:
		return nil, nil, nil, refuse("Invalid calloutStatus: use Enabled or Disabled")
	}
	if nc.GenerateAuthorizationHeader, r = f.boolean("generateAuthorizationHeader", true); r != nil {
		return nil, nil, nil, r
	}
	if nc.AllowMergeFieldsInHeader, r = f.boolean("allowMergeFieldsInHeader", false); r != nil {
		return nil, nil, nil, r
	}
	if nc.AllowMergeFieldsInBody, r = f.boolean("allowMergeFieldsInBody", false); r != nil {
		return nil, nil, nil, r
	}
	if nc.Kind == Legacy {
		secrets, r := parseLegacy(nc, f, params)
		if r != nil {
			return nil, nil, nil, r
		}
		return nc, secrets, stripped, nil
	}
	for _, field := range legacyOnly {
		if _, ok := f[field]; ok {
			return nil, nil, nil, refuse("Field " + field + " is only supported in a Legacy Named Credential")
		}
	}
	if r := parseNamedParameters(nc, params); r != nil {
		return nil, nil, nil, r
	}
	return nc, nil, stripped, nil
}

func isLegacyOnly(name string) bool {
	for _, n := range legacyOnly {
		if n == name {
			return true
		}
	}
	return false
}

// parseLegacy reads a Legacy credential's fields (D104-16, D104-19). An
// absent protocol reads as NoAuthentication and an absent principalType as
// NamedUser with Password, else Anonymous (assumed). A non-empty password is a secret.
func parseLegacy(nc *NamedCredential, f fields, params []*mdapi.Node) ([]Secret, *Refusal) {
	if len(params) > 0 {
		return nil, refuse("namedCredentialParameters are not supported in a Legacy Named Credential")
	}
	if _, ok := f["endpoint"]; !ok {
		return nil, refuse("Required field endpoint is missing")
	}
	if r := checkURL("endpoint", f["endpoint"], true); r != nil {
		return nil, r
	}
	nc.URL = f.trimmed("endpoint")
	switch nc.Protocol = f.trimmed("protocol"); nc.Protocol {
	case "":
		nc.Protocol = NoAuthentication
	case NoAuthentication, "Password":
	default:
		return nil, refuse("Unsupported protocol: " + nc.Protocol)
	}
	switch nc.PrincipalType = f.trimmed("principalType"); nc.PrincipalType {
	case "":
		// A password belongs to a named user; no protocol to nobody.
		nc.PrincipalType = "Anonymous"
		if nc.Protocol == "Password" {
			nc.PrincipalType = "NamedUser"
		}
	case "Anonymous", "NamedUser":
	default:
		return nil, refuse("Unsupported principalType: " + nc.PrincipalType)
	}
	if nc.PrincipalType == "Anonymous" && nc.Protocol == "Password" {
		return nil, refuse("protocol Password needs principalType NamedUser")
	}
	if _, ok := f["password"]; ok && nc.Protocol != "Password" {
		return nil, refuse("Field password needs protocol Password")
	}
	nc.Username = f.trimmed("username")
	if pw := f["password"]; pw != "" {
		return []Secret{{Name: "Password", Value: pw}}, nil
	}
	return nil, nil
}
