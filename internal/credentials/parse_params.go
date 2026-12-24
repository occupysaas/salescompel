package credentials

import (
	"fmt"
	"strconv"
	"strings"

	"salescompel/internal/mdapi"
)

// paramFields reads one parameter element. allowed lists the fields kept
// besides parameterName, parameterType, parameterValue and sequenceNumber;
// description is accepted and not kept (no column holds it). Any other
// field is refused.
func paramFields(n *mdapi.Node, element string, allowed ...string) (fields, *Refusal) {
	where := " in " + element
	f := fields{}
	for _, c := range n.Children {
		switch {
		case c.Name == "parameterName" || c.Name == "parameterType" || c.Name == "parameterValue" ||
			c.Name == "sequenceNumber" || c.Name == "description" || contains(allowed, c.Name):
			if r := f.add(c, where); r != nil {
				return nil, r
			}
		default:
			return nil, refuse("Unsupported field" + where + ": " + c.Name)
		}
	}
	if f.trimmed("parameterType") == "" {
		return nil, refuse("Required field parameterType" + where + " is missing")
	}
	if f.trimmed("parameterName") == "" {
		return nil, refuse("Required field parameterName" + where + " is missing")
	}
	return f, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// foldKey matches names as the tables' lower(name COLLATE "C") indexes do:
// A to Z only.
func foldKey(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// parseNamedParameters reads a SecuredEndpoint's parameters (D104-18): one
// Url, one Authentication, HttpHeaders, and the two namespace parameters.
func parseNamedParameters(nc *NamedCredential, params []*mdapi.Node) *Refusal {
	const element = "namedCredentialParameters"
	urls, auths := 0, 0
	headers := map[string]bool{}
	for _, p := range params {
		f, r := paramFields(p, element, "externalCredential")
		if r != nil {
			return r
		}
		typ := f.trimmed("parameterType")
		if typ != "Authentication" && f["externalCredential"] != "" {
			return refuse("Field externalCredential is only supported in an Authentication parameter")
		}
		switch typ {
		case "Url":
			if urls++; urls > 1 {
				return refuse("A Named Credential has one Url parameter")
			}
			if r := checkURL("Url", f["parameterValue"], false); r != nil {
				return r
			}
			nc.URL = f.trimmed("parameterValue")
		case "Authentication":
			if auths++; auths > 1 {
				return refuse("A Named Credential has one Authentication parameter")
			}
			ec := strings.TrimSpace(f["externalCredential"])
			if ec == "" {
				return refuse("Required field externalCredential in the Authentication parameter is missing")
			}
			if r := checkName("External Credential", ec); r != nil {
				return r
			}
			nc.ExternalCredential = ec
		case "HttpHeader":
			name := f.trimmed("parameterName")
			if headers[foldKey(name)] {
				return refuse(fmt.Sprintf("Duplicate HttpHeader %s", name))
			}
			headers[foldKey(name)] = true
			// Headers without a sequenceNumber keep their order in the file.
			seq, r := f.sequence(len(nc.Headers)+1, " in HttpHeader "+name)
			if r != nil {
				return r
			}
			checked, r := checkHeader("HttpHeader", name, f["parameterValue"])
			if r != nil {
				return r
			}
			nc.Headers = append(nc.Headers, Header{Name: name, Value: f["parameterValue"], Sequence: seq, Checked: checked})
		case "AllowedManagedPackageNamespaces", "ManagedByNamespace":
			if nc.Namespaces == nil {
				nc.Namespaces = map[string]string{}
			}
			if _, ok := nc.Namespaces[typ]; ok {
				return refuse("A Named Credential has one " + typ + " parameter")
			}
			nc.Namespaces[typ] = f["parameterValue"]
		default:
			return refuse("Unsupported parameterType: " + typ)
		}
	}
	if urls == 0 {
		return refuse("A SecuredEndpoint Named Credential needs a Url parameter")
	}
	if auths == 0 {
		return refuse("A SecuredEndpoint Named Credential needs an Authentication parameter naming an External Credential")
	}
	return nil
}

// ParseExternalCredential parses an ExternalCredential file named name
// (D104-16, D104-20). It holds no secret: principals' secrets are entered
// in Setup.
func ParseExternalCredential(name string, root *mdapi.Node) (*ExternalCredential, *mdapi.Node, error) {
	if root == nil || root.Name != "ExternalCredential" {
		return nil, nil, refuse("The file's root element must be ExternalCredential")
	}
	if r := checkName("External Credential", name); r != nil {
		return nil, nil, r
	}
	stripped := &mdapi.Node{Name: root.Name, Attr: root.Attr}
	f := fields{}
	var params []*mdapi.Node
	for _, c := range root.Children {
		switch c.Name {
		case "externalCredentialParameters":
			params = append(params, c)
		case "label", "description", "authenticationProtocol":
			if r := f.add(c, ""); r != nil {
				return nil, nil, r
			}
		default:
			if r := checkKept(c, externalKnown); r != nil {
				return nil, nil, r
			}
			stripped.Children = append(stripped.Children, c)
		}
	}
	for _, a := range root.Attr {
		if strings.Contains(foldKey(a.Name.Local), "password") {
			return nil, nil, refuse("Unsupported attribute: " + a.Name.Local)
		}
	}
	ec := &ExternalCredential{Name: name, Description: f["description"]}
	var r *Refusal
	if ec.Label, r = f.label(); r != nil {
		return nil, nil, r
	}
	switch ec.Protocol = f.trimmed("authenticationProtocol"); ec.Protocol {
	case "":
		return nil, nil, refuse("Required field authenticationProtocol is missing")
	case NoAuthentication, Basic, Custom, Oauth:
	default:
		return nil, nil, refuse("Unsupported authenticationProtocol: " + ec.Protocol)
	}
	if r := parseExternalParameters(ec, params); r != nil {
		return nil, nil, r
	}
	return ec, stripped, nil
}

// externalKnown reports an External Credential element this package reads,
// in lower case.
func externalKnown(lower string) bool {
	switch lower {
	case "label", "description", "authenticationprotocol", "externalcredentialparameters":
		return true
	}
	return false
}

// oauthOnly are the parameter types an Oauth credential needs and no other
// protocol takes, one each.
var oauthOnly = map[string]bool{AuthProtocolVariant: true, AuthProviderURL: true}

func parseExternalParameters(ec *ExternalCredential, params []*mdapi.Node) *Refusal {
	const element = "externalCredentialParameters"
	seen := map[string]bool{}
	for _, p := range params {
		f, r := paramFields(p, element, "principal")
		if r != nil {
			return r
		}
		typ, name, value := f.trimmed("parameterType"), f.trimmed("parameterName"), f["parameterValue"]
		if typ != "NamedPrincipal" && f["principal"] != "" {
			return refuse("Field principal is only supported in a NamedPrincipal parameter")
		}
		key := typ + "\x00" + foldKey(name)
		if seen[key] {
			return refuse(fmt.Sprintf("Duplicate %s parameter %s", typ, name))
		}
		seen[key] = true
		if len(name) > 255 {
			return refuse(fmt.Sprintf("%s parameterName is longer than 255 characters", typ))
		}
		if oauthOnly[typ] && ec.Protocol != Oauth {
			return refuse(typ + " is only supported with authenticationProtocol Oauth")
		}
		if oauthOnly[typ] && ec.has(typ) {
			return refuse("An External Credential has one " + typ + " parameter")
		}
		var seq *int
		if _, ok := f["sequenceNumber"]; ok || typ == AuthHeader {
			// An AuthHeader without one takes its place among the AuthHeaders.
			n, r := f.sequence(ec.count(AuthHeader)+1, " in "+typ+" "+name)
			if r != nil {
				return r
			}
			seq = &n
		}
		switch typ {
		case "NamedPrincipal":
			// A principal without a sequenceNumber ranks 1 (assumed).
			n := 1
			if seq != nil {
				n = *seq
			}
			principal := strings.TrimSpace(f["principal"])
			if len(principal) > 80 {
				return refuse("principal of NamedPrincipal " + name + " is longer than 80 characters")
			}
			ec.Principals = append(ec.Principals, Principal{Name: name, Sequence: n, PermissionSet: principal})
			continue
		case AuthHeader:
			if ec.Protocol != Custom {
				return refuse("AuthHeader is only supported with authenticationProtocol Custom")
			}
			checked, r := checkHeader("AuthHeader", name, value)
			if r != nil {
				return r
			}
			ec.Parameters = append(ec.Parameters, Parameter{Type: typ, Name: name, Value: value, Sequence: seq, Checked: checked})
			continue
		case AuthParameter:
		case AuthProtocolVariant:
			value = strings.TrimSpace(value)
			if value != "ClientCredentialsClientSecret" && value != "ClientCredentialsClientSecretBasic" {
				return refuse("Unsupported AuthProtocolVariant: use ClientCredentialsClientSecret or ClientCredentialsClientSecretBasic")
			}
		case AuthProviderURL:
			// The token request carries the client secret: https only (assumed).
			if r := checkURL("AuthProviderUrl", value, false); r != nil {
				return r
			}
			value = strings.TrimSpace(value)
		case AdditionalRefreshStatusCode:
			value = strings.TrimSpace(value)
			if code, err := strconv.Atoi(value); err != nil || code < 100 || code > 599 || strconv.Itoa(code) != value {
				return refuse("Invalid AdditionalRefreshStatusCode: use an HTTP status from 100 to 599")
			}
		default:
			return refuse("Unsupported parameterType: " + typ)
		}
		ec.Parameters = append(ec.Parameters, Parameter{Type: typ, Name: name, Value: value, Sequence: seq})
	}
	if ec.Protocol == Oauth {
		for _, typ := range []string{AuthProtocolVariant, AuthProviderURL} {
			if !ec.has(typ) {
				return refuse("An Oauth External Credential needs an " + typ + " parameter")
			}
		}
	}
	return nil
}

func (ec *ExternalCredential) count(typ string) int {
	n := 0
	for _, p := range ec.Parameters {
		if p.Type == typ {
			n++
		}
	}
	return n
}

func (ec *ExternalCredential) has(typ string) bool {
	for _, p := range ec.Parameters {
		if p.Type == typ {
			return true
		}
	}
	return false
}
