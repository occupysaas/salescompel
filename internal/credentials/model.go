// Package credentials holds Named and External Credentials (Plan 104): their
// model, the parsing and refusals of their metadata, and (later tasks) their
// tables, secrets, principal access, conversion and key rotation.
package credentials

import (
	"strings"

	"salescompel/internal/formula"
)

// Named Credential kinds (namedCredentialType).
const (
	SecuredEndpoint = "SecuredEndpoint"
	Legacy          = "Legacy"
)

// External Credential protocols (authenticationProtocol) this plan builds
// (D104-16).
const (
	NoAuthentication = "NoAuthentication"
	Basic            = "Basic"
	Custom           = "Custom"
	Oauth            = "Oauth"
)

// External Credential parameter types kept in external_credential_parameters.
const (
	AuthHeader                  = "AuthHeader"
	AuthParameter               = "AuthParameter"
	AuthProtocolVariant         = "AuthProtocolVariant"
	AuthProviderURL             = "AuthProviderUrl"
	AdditionalRefreshStatusCode = "AdditionalRefreshStatusCode"
)

// NamedCredential is one namedCredentials/<Name>.namedCredential file.
type NamedCredential struct {
	Name, Label, Description string
	Kind                     string // SecuredEndpoint or Legacy
	CalloutStatus            string // Enabled or Disabled
	GenerateAuthorizationHeader,
	AllowMergeFieldsInHeader,
	AllowMergeFieldsInBody bool

	// SecuredEndpoint: the Url parameter, the Authentication parameter's
	// External Credential, the HttpHeader parameters and the two namespace
	// parameters (stored without effect), keyed by parameter type.
	// Legacy: URL is the endpoint.
	URL                string
	ExternalCredential string
	Headers            []Header
	Namespaces         map[string]string

	// Legacy only.
	PrincipalType, Protocol, Username string
}

// Header is a Named Credential HttpHeader or an External Credential
// AuthHeader: a name and a header value checked by formula.CheckHeader.
type Header struct {
	Name, Value string
	Sequence    int
	Checked     *formula.HeaderValue
}

// ExternalCredential is one externalCredentials/<Name>.externalCredential file.
type ExternalCredential struct {
	Name, Label, Description string
	Protocol                 string
	Parameters               []Parameter
	Principals               []Principal
}

// Parameter is a kept External Credential parameter other than a principal.
// Sequence is set for AuthHeader; Checked holds an AuthHeader's checked
// value.
type Parameter struct {
	Type, Name, Value string
	Sequence          *int
	Checked           *formula.HeaderValue
}

// Principal is a NamedPrincipal. PermissionSet is the principal element, a
// permission set name resolved when access is checked (D104-20).
type Principal struct {
	Name          string
	Sequence      int
	PermissionSet string
}

// Secret is a value found in metadata that must be sealed, never stored as
// metadata: only a legacy credential's password (D104-19).
type Secret struct {
	Name, Value string
}

// String keeps the value out of formatted output (%v, %s, and %v of a
// struct or slice that holds a Secret).
func (Secret) String() string { return "credentials.Secret(redacted)" }

// GoString keeps the value out of %#v output.
func (Secret) GoString() string { return "credentials.Secret(redacted)" }

// Refusal is a deploy-time refusal of a component (D104-09). Its message
// names the element and never holds a secret.
type Refusal struct{ Message string }

func (r *Refusal) Error() string { return r.Message }

// Unsupported reports a refusal of a part SalesCompel doesn't build (an
// element, value or form it refuses), unlike a file that is invalid in any
// case (a required field missing, a value out of range, a duplicate). The
// dry run reports only the first as credential-part-unsupported (D104-11).
func (r *Refusal) Unsupported() bool {
	return strings.HasPrefix(r.Message, "Unsupported ") || strings.Contains(r.Message, " not supported")
}

func refuse(msg string) *Refusal { return &Refusal{Message: msg} }
