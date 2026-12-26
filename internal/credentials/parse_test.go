package credentials

import (
	"errors"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

// marker stands for a password; tests print only whether it was found.
const marker = "PW-MARKER-7f3a9c"

func tree(t *testing.T, xml string) *mdapi.Node {
	t.Helper()
	n, err := mdapi.ParseTree("x", []byte(`<?xml version="1.0" encoding="UTF-8"?>`+xml))
	if err != nil {
		t.Fatalf("ParseTree: %v", err)
	}
	return n
}

func nc(body string) string {
	return `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata">` + body + `</NamedCredential>`
}
func ec(body string) string {
	return `<ExternalCredential xmlns="http://soap.sforce.com/2006/04/metadata">` + body + `</ExternalCredential>`
}
func param(typ, name, value, extra string) string {
	return `<namedCredentialParameters><parameterName>` + name + `</parameterName><parameterType>` + typ +
		`</parameterType><parameterValue>` + value + `</parameterValue>` + extra + `</namedCredentialParameters>`
}
func eparam(typ, name, value, extra string) string {
	return `<externalCredentialParameters><parameterName>` + name + `</parameterName><parameterType>` + typ +
		`</parameterType><parameterValue>` + value + `</parameterValue>` + extra + `</externalCredentialParameters>`
}

const secured = `<label>Api</label><namedCredentialType>SecuredEndpoint</namedCredentialType>`

var urlAndAuth = param("Url", "DefaultEndpoint", "https://api.example.com/v1", "") +
	`<namedCredentialParameters><parameterName>DefaultAuth</parameterName><parameterType>Authentication</parameterType><externalCredential>Ext</externalCredential></namedCredentialParameters>`

func TestParseNamedCredential(t *testing.T) {
	t.Parallel()
	got, secrets, stripped, err := ParseNamedCredential("Api_1", tree(t, nc(secured+urlAndAuth+
		param("HttpHeader", "X-Token", "Bearer {!$Credential.Ext.Token}", "<sequenceNumber>2</sequenceNumber>")+
		param("HttpHeader", "X-Plain", "fixed", "")+
		param("ManagedByNamespace", "M", "ns1", "")+
		`<description>About</description><someFutureField>kept</someFutureField>`)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Api_1" || got.Label != "Api" || got.Description != "About" || got.Kind != SecuredEndpoint ||
		got.URL != "https://api.example.com/v1" || got.ExternalCredential != "Ext" || got.Namespaces["ManagedByNamespace"] != "ns1" {
		t.Fatalf("%+v", got)
	}
	// Defaults (D104-17).
	if got.CalloutStatus != "Enabled" || !got.GenerateAuthorizationHeader || got.AllowMergeFieldsInHeader || got.AllowMergeFieldsInBody {
		t.Fatalf("defaults: %+v", got)
	}
	if len(got.Headers) != 2 || got.Headers[0].Name != "X-Token" || got.Headers[0].Sequence != 2 || got.Headers[1].Sequence != 2 ||
		got.Headers[0].Checked == nil || len(got.Headers[0].Checked.Refs()) != 1 {
		t.Fatalf("headers: %+v", got.Headers)
	}
	if secrets != nil {
		t.Fatal("secrets from a SecuredEndpoint")
	}
	if len(stripped.Children) != 1 || stripped.Children[0].Name != "someFutureField" || stripped.Name != "NamedCredential" {
		t.Fatalf("stripped: %s", stripped.Marshal())
	}

	long := "X-" + strings.Repeat("h", 253)
	if got, _, _, err := ParseNamedCredential("Api", tree(t, nc(secured+urlAndAuth+param("HttpHeader", long, "v", "")))); err != nil || got.Headers[0].Name != long {
		t.Fatalf("255-character header name: %v", err)
	}
	got, _, _, err = ParseNamedCredential("Api", tree(t, nc(secured+urlAndAuth+param("AllowedManagedPackageNamespaces", "N", "a,b", ""))))
	if err != nil || got.Namespaces["AllowedManagedPackageNamespaces"] != "a,b" {
		t.Fatalf("namespaces: %+v %v", got, err)
	}
	flags := `<calloutStatus>Disabled</calloutStatus><generateAuthorizationHeader>false</generateAuthorizationHeader>` +
		`<allowMergeFieldsInHeader>true</allowMergeFieldsInHeader><allowMergeFieldsInBody> true </allowMergeFieldsInBody>`
	got, _, _, err = ParseNamedCredential("Api", tree(t, nc(secured+flags+urlAndAuth)))
	if err != nil || got.CalloutStatus != "Disabled" || got.GenerateAuthorizationHeader || !got.AllowMergeFieldsInHeader || !got.AllowMergeFieldsInBody {
		t.Fatalf("flags: %+v %v", got, err)
	}
}

func TestParseLegacy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		body, principal, protocol string
		secret                    bool
	}{
		{`<label>L</label><namedCredentialType>Legacy</namedCredentialType><endpoint>https://h.example.com/p</endpoint>`, "Anonymous", NoAuthentication, false},
		// Before API 56.0 a file had no namedCredentialType.
		{`<label>L</label><endpoint>http://h.example.com</endpoint><principalType>Anonymous</principalType><protocol>NoAuthentication</protocol>`, "Anonymous", NoAuthentication, false},
		{`<label>L</label><endpoint>https://h.example.com</endpoint><principalType>NamedUser</principalType><protocol>Password</protocol><username>u</username><password>` + marker + `</password>`, "NamedUser", "Password", true},
		{`<label>L</label><endpoint>https://h.example.com</endpoint><protocol>Password</protocol><password>` + marker + `</password>`, "NamedUser", "Password", true},
		// A retrieve sent back carries no password.
		{`<label>L</label><endpoint>https://h.example.com</endpoint><principalType>NamedUser</principalType><protocol>Password</protocol><username>u</username>`, "NamedUser", "Password", false},
	} {
		got, secrets, stripped, err := ParseNamedCredential("Leg", tree(t, nc(tc.body+`<other>x</other>`)))
		if err != nil {
			t.Fatalf("%s: %v", tc.body[:40], err)
		}
		if got.Kind != Legacy || got.PrincipalType != tc.principal || got.Protocol != tc.protocol || got.URL == "" {
			t.Fatalf("%+v", got)
		}
		if found := len(secrets) == 1 && secrets[0].Name == "Password" && secrets[0].Value == marker; found != tc.secret || (!tc.secret && len(secrets) != 0) {
			t.Fatalf("password found=%v, want %v", found, tc.secret)
		}
		if strings.Contains(string(stripped.Marshal()), marker) || strings.Contains(string(stripped.Marshal()), "password") {
			t.Fatal("the stripped node holds the password")
		}
		if got.Username != "" && got.Username != "u" {
			t.Fatal("username")
		}
	}
}

func TestParseExternalCredential(t *testing.T) {
	t.Parallel()
	got, stripped, err := ParseExternalCredential("Ext", tree(t, ec(`<label>Ext</label><authenticationProtocol>Custom</authenticationProtocol>`+
		eparam("NamedPrincipal", "Main", "", "<sequenceNumber>2</sequenceNumber><principal>Callers</principal>")+
		eparam("NamedPrincipal", "Backup", "", "")+
		eparam("AuthHeader", "X-Key", "{!$Credential.Ext.Key}", "<sequenceNumber>1</sequenceNumber>")+
		eparam("AuthParameter", "Region", "eu", "<description>where</description>")+
		eparam("AdditionalRefreshStatusCode", "Code", "403", "")+
		`<futureThing>kept</futureThing>`)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Protocol != Custom || len(got.Principals) != 2 || got.Principals[0] != (Principal{"Main", 2, "Callers"}) || got.Principals[1] != (Principal{"Backup", 1, ""}) {
		t.Fatalf("%+v", got)
	}
	if len(got.Parameters) != 3 || got.Parameters[0].Type != AuthHeader || *got.Parameters[0].Sequence != 1 || got.Parameters[0].Checked == nil ||
		got.Parameters[1] != (Parameter{Type: AuthParameter, Name: "Region", Value: "eu"}) || got.Parameters[2].Value != "403" {
		t.Fatalf("parameters: %+v", got.Parameters)
	}
	if len(stripped.Children) != 1 || stripped.Children[0].Name != "futureThing" {
		t.Fatalf("stripped: %s", stripped.Marshal())
	}
	got, _, err = ParseExternalCredential("Ext", tree(t, ec(`<label>E</label><authenticationProtocol>Custom</authenticationProtocol>`+
		eparam("AuthParameter", "A", "v", "")+eparam("AuthHeader", "X-A", "a", "")+eparam("AuthHeader", "X-B", "b", ""))))
	if err != nil || *got.Parameters[1].Sequence != 1 || *got.Parameters[2].Sequence != 2 || got.Parameters[0].Sequence != nil {
		t.Fatalf("AuthHeader default sequence: %+v %v", got, err)
	}
	for _, body := range []string{
		`<label>E</label><authenticationProtocol>NoAuthentication</authenticationProtocol>`,
		`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("NamedPrincipal", "P", "", ""),
		`<label>E</label><authenticationProtocol>Oauth</authenticationProtocol>` + eparam("AuthProtocolVariant", "V", "ClientCredentialsClientSecretBasic", "") +
			eparam("AuthProviderUrl", "U", "https://login.example.com/token", "") + eparam("NamedPrincipal", "P", "", ""),
	} {
		if _, _, err := ParseExternalCredential("E", tree(t, ec(body))); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestParseRefusals(t *testing.T) {
	t.Parallel()
	legacy := `<label>L</label><namedCredentialType>Legacy</namedCredentialType><endpoint>https://h.example.com</endpoint>`
	oauth := `<label>E</label><authenticationProtocol>Oauth</authenticationProtocol>`
	variant := eparam("AuthProtocolVariant", "V", "ClientCredentialsClientSecret", "")
	tokenURL := eparam("AuthProviderUrl", "U", "https://login.example.com/token", "")
	for _, tc := range []struct{ name, xml, want string }{
		{"Api", nc(`<label>A</label><namedCredentialType>PrivateEndpoint</namedCredentialType>`), "Unsupported namedCredentialType: PrivateEndpoint"},
		{"Api", nc(`<label>A</label><namedCredentialType>Standard</namedCredentialType>`), "Unsupported namedCredentialType: Standard"},
		{"Api", nc(secured), "A SecuredEndpoint Named Credential needs a Url parameter"},
		{"Api", nc(secured + param("Url", "U", "https://a.example.com", "")), "needs an Authentication parameter"},
		{"Api", nc(secured + urlAndAuth + param("Url", "U2", "https://b.example.com", "")), "A Named Credential has one Url parameter"},
		{"Api", nc(secured + param("Url", "U", "https://a.example.com/p?x=1", "") + urlAndAuth[len(param("Url", "DefaultEndpoint", "https://api.example.com/v1", "")):]), "a query string is not supported"},
		{"Api", nc(secured + param("Url", "U", "http://a.example.com", "")), "Invalid Url: use https://"},
		{"Api", nc(secured + param("Url", "U", "https://user:pw@a.example.com", "")), "a user name or password"},
		{"Api", nc(secured + param("Url", "U", "/relative", "")), "Invalid Url: use an absolute"},
		{"Api", nc(secured + urlAndAuth + param("ClientCertificate", "C", "", "<certificate>c</certificate>")), "Unsupported field in namedCredentialParameters: certificate"},
		{"Api", nc(secured + urlAndAuth + param("ClientCertificate", "C", "", "")), "Unsupported parameterType: ClientCertificate"},
		{"Api", nc(secured + urlAndAuth + param("OutboundNetworkConnection", "O", "x", "")), "Unsupported parameterType: OutboundNetworkConnection"},
		{"Api", nc(secured + urlAndAuth + param("HttpHeader", "X-A", "{!IF(true,'a','b')}", "")), "Header X-A: Function IF is not supported in header formulas"},
		{"Api", nc(secured + urlAndAuth + param("HttpHeader", "X-A", "{!$Credential.Ext.T", "")), "Header X-A: Syntax error in the header formula (line 1, column 1)"},
		{"Api", nc(secured + urlAndAuth + param("HttpHeader", "Host", "h", "")), "Header Host can't be set by a credential"},
		{"Api", nc(secured + urlAndAuth + param("HttpHeader", "Proxy-Authorization", "h", "")), "Header Proxy-Authorization can't be set"},
		{"Api", nc(secured + urlAndAuth + param("HttpHeader", "Bad Name", "h", "")), "Invalid HttpHeader name"},
		{"Api", nc(secured + urlAndAuth + param("HttpHeader", "X-A", "a&#10;b", "")), "a line break or NUL is not allowed"},
		{"Api", nc(secured + urlAndAuth + param("HttpHeader", "X-A", "a", "") + param("HttpHeader", "x-a", "b", "")), "Duplicate HttpHeader x-a"},
		{"Api", nc(secured + urlAndAuth + `<password>` + marker + `</password>`), "Field password is only supported in a Legacy Named Credential"},
		{"Api", nc(secured + urlAndAuth + `<endpoint>https://x.example.com</endpoint>`), "Field endpoint is only supported in a Legacy"},
		{"Api", nc(secured + urlAndAuth + `<calloutStatus>Off</calloutStatus>`), "Invalid calloutStatus"},
		{"Api", nc(secured + urlAndAuth + `<generateAuthorizationHeader>yes</generateAuthorizationHeader>`), "Invalid generateAuthorizationHeader"},
		{"Api", nc(`<namedCredentialType>SecuredEndpoint</namedCredentialType>` + urlAndAuth), "Required field label is missing"},
		{"Api", nc(secured + `<label>B</label>` + urlAndAuth), "Duplicate element label"},
		{"Api", nc(legacy + `<principalType>PerUser</principalType>`), "Unsupported principalType: PerUser"},
		{"Api", nc(legacy + `<protocol>Oauth</protocol>`), "Unsupported protocol: Oauth"},
		{"Api", nc(legacy + `<protocol>AwsSv4</protocol>`), "Unsupported protocol: AwsSv4"},
		{"Api", nc(legacy + `<oauthToken>` + marker + `</oauthToken>`), "Unsupported field: oauthToken"},
		{"Api", nc(legacy + `<jwtIssuer>i</jwtIssuer>`), "Unsupported field: jwtIssuer"},
		{"Api", nc(legacy + `<awsRegion>r</awsRegion>`), "Unsupported field: awsRegion"},
		{"Api", nc(legacy + `<certificate>c</certificate>`), "Unsupported field: certificate"},
		{"Api", nc(legacy + `<authProvider>a</authProvider>`), "Unsupported field: authProvider"},
		{"Api", nc(`<label>L</label><namedCredentialType>Legacy</namedCredentialType>`), "Required field endpoint is missing"},
		{"Api", nc(legacy + param("Url", "U", "https://a.example.com", "")), "namedCredentialParameters are not supported in a Legacy"},
		{"Api", nc(`<label>L</label><endpoint>https://h.example.com?k=` + marker + `</endpoint>`), "Invalid endpoint: a query string"},
		{"Api", ec(`<label>E</label>`), "The file's root element must be NamedCredential"},
		{"1Api", nc(secured + urlAndAuth), `Invalid Named Credential name "1Api"`},
		{"Api__x", nc(secured + urlAndAuth), "Invalid Named Credential name"},
		{"Api_", nc(secured + urlAndAuth), "Invalid Named Credential name"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>AwsSv4</authenticationProtocol>`), "Unsupported authenticationProtocol: AwsSv4"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Jwt</authenticationProtocol>`), "Unsupported authenticationProtocol: Jwt"},
		{"Ext", ec(`<label>E</label>`), "Required field authenticationProtocol is missing"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("PerUserPrincipal", "P", "", "")), "Unsupported parameterType: PerUserPrincipal"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("NamedPrincipal", "P", "", "<parameterGroup>g</parameterGroup>")), "Unsupported field in externalCredentialParameters: parameterGroup"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("SigningCertificate", "S", "", "")), "Unsupported parameterType: SigningCertificate"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("AuthHeader", "X-A", "a", "")), "AuthHeader is only supported with authenticationProtocol Custom"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Custom</authenticationProtocol>` + eparam("AuthHeader", "X-A", "{!HMAC('a')}", "")), "Header X-A: Function HMAC is not supported"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + variant), "AuthProtocolVariant is only supported with authenticationProtocol Oauth"},
		{"Ext", ec(oauth + tokenURL), "An Oauth External Credential needs an AuthProtocolVariant parameter"},
		{"Ext", ec(oauth + variant), "An Oauth External Credential needs an AuthProviderUrl parameter"},
		{"Ext", ec(oauth + variant + tokenURL + eparam("AuthProviderUrl", "U2", "https://b.example.com", "")), "An External Credential has one AuthProviderUrl parameter"},
		{"Ext", ec(oauth + eparam("AuthProtocolVariant", "V", "JwtBearer", "") + tokenURL), "Unsupported AuthProtocolVariant"},
		{"Ext", ec(oauth + variant + eparam("AuthProviderUrl", "U", "https://l.example.com/t?secret=1", "")), "Invalid AuthProviderUrl: a query string"},
		{"Ext", ec(oauth + variant + tokenURL + eparam("AdditionalRefreshStatusCode", "C", "40x", "")), "Invalid AdditionalRefreshStatusCode"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("NamedPrincipal", "P", "", "") + eparam("NamedPrincipal", "p", "", "")), "Duplicate NamedPrincipal parameter p"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("NamedPrincipal", "P", "", "<sequenceNumber>x</sequenceNumber>")), "Invalid sequenceNumber"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("AuthParameter", "A", "v", "<principal>Ps</principal>")), "Field principal is only supported in a NamedPrincipal parameter"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol><externalCredentialParameters><parameterType>NamedPrincipal</parameterType></externalCredentialParameters>`), "Required field parameterName"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>JwtExchange</authenticationProtocol>`), "Unsupported authenticationProtocol: JwtExchange"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Password</authenticationProtocol>`), "Unsupported authenticationProtocol: Password"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>NoAuth</authenticationProtocol>`), "Unsupported authenticationProtocol: NoAuth"},
		{"Api", nc(legacy + `<protocol>Jwt</protocol>`), "Unsupported protocol: Jwt"},
		{"Api", nc(legacy + `<protocol>JwtExchange</protocol>`), "Unsupported protocol: JwtExchange"},
		{"Api", nc(legacy + `<authTokenEndpointUrl>` + marker + `</authTokenEndpointUrl>`), "Unsupported field: authTokenEndpointUrl"},
		{"Api", nc(legacy + `<outboundNetworkConnection>` + marker + `</outboundNetworkConnection>`), "Unsupported field: outboundNetworkConnection"},
		{"Api", nc(legacy + `<OAuthToken>` + marker + `</OAuthToken>`), "Unsupported field: OAuthToken"},
		{"Api", nc(legacy + `<AwsAccessSecret>` + marker + `</AwsAccessSecret>`), "Unsupported field: AwsAccessSecret"},
		{"Api", nc(legacy + `<JWTIssuer>` + marker + `</JWTIssuer>`), "Unsupported field: JWTIssuer"},
		{"Api", nc(legacy + `<Password>` + marker + `</Password>`), "Unsupported field: Password"},
		{"Api", nc(legacy + `<PASSWORD>` + marker + `</PASSWORD>`), "Unsupported field: PASSWORD"},
		{"Api", nc(legacy + `<Endpoint>` + marker + `</Endpoint>`), "Unsupported field: Endpoint"},
		{"Api", nc(legacy + `<NamedCredentialParameters>` + marker + `</NamedCredentialParameters>`), "Unsupported field: NamedCredentialParameters"},
		{"Api", nc(legacy + `<clientPassword>` + marker + `</clientPassword>`), "Unsupported field: clientPassword"},
		{"Api", nc(legacy + `<future><inner><userPassword>` + marker + `</userPassword></inner></future>`), "Unsupported field: userPassword"},
		{"Api", nc(legacy + `<future adminPassword="` + marker + `">x</future>`), "Unsupported attribute: adminPassword"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol><Password>` + marker + `</Password>`), "Unsupported field: Password"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol><Label>x</Label>`), "Unsupported field: Label"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("AuthProvider", "X", "v", "")), "Unsupported parameterType: AuthProvider"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("AuthProviderUrlQueryParameter", "X", "v", "")), "Unsupported parameterType: AuthProviderUrlQueryParameter"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("AwsStsPrincipal", "X", "v", "")), "Unsupported parameterType: AwsStsPrincipal"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("ExternalAuthIdentityProvider", "X", "v", "")), "Unsupported parameterType: ExternalAuthIdentityProvider"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("JwtBodyClaim", "X", "v", "")), "Unsupported parameterType: JwtBodyClaim"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Basic</authenticationProtocol>` + eparam("JwtHeaderClaim", "X", "v", "")), "Unsupported parameterType: JwtHeaderClaim"},
		{"Api", nc(secured + param("Url", "U", "https://a.example.com/p#frag", "")), "a fragment is not supported"},
		{"Api", nc(secured + param("Url", "U", "ftp://a.example.com/p", "")), "Invalid Url: use https://"},
		{"Api", nc(secured + param("Url", "U", "https:opaque", "")), "Invalid Url: use an absolute"},
		{"Api", nc(secured + param("Url", "U", "https://a.example.com", "<externalCredential>Ext</externalCredential>")), "Field externalCredential is only supported in an Authentication parameter"},
		{"Api", nc(secured + param("Url", "U", "https://a.example.com", "") + param("Authentication", "A", "", "")), "Required field externalCredential in the Authentication parameter is missing"},
		{"Api", nc(secured + urlAndAuth + param("Authentication", "A2", "", "<externalCredential>Ext2</externalCredential>")), "A Named Credential has one Authentication parameter"},
		{"Api", nc(secured + urlAndAuth + `<description><b>x</b></description>`), "Element description must hold text only"},
		{"Api", nc(`<label>` + strings.Repeat("l", 256) + `</label><namedCredentialType>SecuredEndpoint</namedCredentialType>` + urlAndAuth), "label is longer than 255 characters"},
		{"Api", nc(secured + urlAndAuth + param("HttpHeader", "X-"+strings.Repeat("h", 254), "v", "")), "HttpHeader name is longer than 255 characters"},
		{"Api", nc(secured + urlAndAuth + param("HttpHeader", "X-A", "{!'Bearer ' '"+marker+"'}", "")), "Header X-A: Syntax error in the header formula"},
		{"Api", nc(legacy + `<principalType>Anonymous</principalType><protocol>Password</protocol>`), "protocol Password needs principalType NamedUser"},
		{"Ext", ec(oauth + variant + eparam("AuthProtocolVariant", "V2", "ClientCredentialsClientSecret", "") + tokenURL), "An External Credential has one AuthProtocolVariant parameter"},
		{"Ext", ec(oauth + variant + eparam("AuthProviderUrl", "U", "http://login.example.com/token", "")), "Invalid AuthProviderUrl: use https://"},
		{"Api", `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata" adminPassword="` + marker + `">` + secured + urlAndAuth + `</NamedCredential>`, "Unsupported attribute: adminPassword"},
		{"Ext", `<ExternalCredential xmlns="http://soap.sforce.com/2006/04/metadata" apiPassword="` + marker + `"><label>E</label><authenticationProtocol>Basic</authenticationProtocol></ExternalCredential>`, "Unsupported attribute: apiPassword"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Custom</authenticationProtocol>` + eparam("AuthHeader", "X-"+strings.Repeat("h", 254), "v", "")), "AuthHeader parameterName is longer than 255 characters"},
		{"Ext", ec(`<label>E</label><authenticationProtocol>Custom</authenticationProtocol>` + eparam("AuthHeader", "X-A", "a", "") + eparam("AuthHeader", "x-a", "b", "")), "Duplicate AuthHeader parameter x-a"},
		{"Api", nc(legacy + `<authStyle>x</authStyle>`), "Unsupported field: authStyle"},
		{"Api", nc(legacy + `<password>` + marker + `</password>`), "Field password needs protocol Password"},
		{"Api", nc(legacy + `<protocol>NoAuthentication</protocol><password>` + marker + `</password>`), "Field password needs protocol Password"},
	} {
		var err error
		if strings.HasPrefix(tc.xml, "<NamedCredential") || tc.want == "The file's root element must be NamedCredential" {
			_, _, _, err = ParseNamedCredential(tc.name, tree(t, tc.xml))
		} else {
			_, _, err = ParseExternalCredential(tc.name, tree(t, tc.xml))
		}
		var r *Refusal
		if !errors.As(err, &r) || !strings.Contains(r.Message, tc.want) {
			t.Errorf("%s: got %v, want %q", tc.want, err, tc.want)
			continue
		}
		if strings.Contains(r.Message, marker) {
			t.Errorf("%s: the refusal quotes a secret", tc.want)
		}
	}
}

// TestSecretNamesRefused: an element or attribute kept in the remainder may
// not carry a name that retrieve strips (password, token, secret), so a
// deploy and its retrieve never differ on one (D104-43).
func TestSecretNamesRefused(t *testing.T) {
	t.Parallel()
	ext := `<label>E</label><authenticationProtocol>NoAuthentication</authenticationProtocol>`
	for _, x := range []string{`<clientSecret>v</clientSecret>`, `<Detail><refreshTOKEN>v</refreshTOKEN></Detail>`, `<detail apiSecret="v">x</detail>`, `<myPassword>v</myPassword>`} {
		_, _, err := ParseExternalCredential("Ext", tree(t, ec(ext+x)))
		var r *Refusal
		if !errors.As(err, &r) || !r.Unsupported() || strings.Contains(r.Message, ">v<") {
			t.Errorf("%s: %v", x, err)
		}
	}
	if _, _, err := ParseExternalCredential("Ext", tree(t, ec(ext+`<someFutureSetting>kept</someFutureSetting>`))); err != nil {
		t.Errorf("an unknown element without such a name: %v", err)
	}
}

// TestRefusalKind: a refused part is Unsupported, an invalid file is not
// (D104-11).
func TestRefusalKind(t *testing.T) {
	t.Parallel()
	for msg, want := range map[string]bool{
		"Unsupported namedCredentialType: PrivateEndpoint":                         true,
		"Invalid Url: a query string is not supported":                             true,
		"namedCredentialParameters are not supported in a Legacy Named Credential": true,
		"Header X-A: Function IF is not supported in header formulas":              true,
		"Required field endpoint is missing":                                       false,
		"Duplicate HttpHeader x-a":                                                 false,
		"Field password is only supported in a Legacy Named Credential":            false,
		"Invalid AdditionalRefreshStatusCode: use an HTTP status from 100 to 599":  false,
	} {
		if got := (&Refusal{Message: msg}).Unsupported(); got != want {
			t.Errorf("%q: %v", msg, got)
		}
	}
}
