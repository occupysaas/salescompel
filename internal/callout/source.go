package callout

import (
	"context"
	"time"
)

// Named Credential kinds, protocols and parameter types as the credential
// tables hold them (internal/credentials keeps the same values; this package
// reads no database and does not import it).
const (
	kindSecured = "SecuredEndpoint"
	kindLegacy  = "Legacy"

	protoNone   = "NoAuthentication"
	protoBasic  = "Basic"
	protoCustom = "Custom"
	protoOauth  = "Oauth"
	// protoPassword is the legacy password protocol.
	protoPassword = "Password"

	paramAuthHeader    = "AuthHeader"
	paramAuthParameter = "AuthParameter"
	paramVariant       = "AuthProtocolVariant"
	paramProviderURL   = "AuthProviderUrl"
	paramRefreshStatus = "AdditionalRefreshStatusCode"

	statusEnabled = "Enabled"
)

// Source loads what one callout needs: the Named Credential, its External
// Credential, the running user's principal and the secrets of the owner
// that authenticates. A credential that does not exist is (nil, nil). A
// Source never puts a secret in an error, and it ends every database
// transaction before it returns, so no transaction is open during the call.
type Source interface {
	Load(ctx context.Context, tenant, user, credential string) (*Loaded, error)
}

// Loaded is what a Source returns. Clear zeroes its secret values.
type Loaded struct {
	Named NamedCredential
	// External is the SecuredEndpoint's External Credential; nil for Legacy.
	External *ExternalCredential
	// Principal is the user's principal with the lowest sequence; nil when
	// the user may use none, and always nil for Legacy.
	Principal *Principal
	// Secrets are the opened secrets of the Legacy Named Credential or of
	// the principal.
	Secrets []OpenSecret
}

// NamedCredential is a Named Credential row with its headers.
type NamedCredential struct {
	ID, Name      string
	Kind          string // SecuredEndpoint or Legacy
	CalloutStatus string // Enabled or Disabled
	URL           string
	GenerateAuthorizationHeader,
	AllowMergeFieldsInHeader,
	AllowMergeFieldsInBody bool
	// Legacy only.
	PrincipalType, Protocol, Username string
	Revision                          int64
	// Headers are the raw header formulas, checked again at run time.
	Headers []Header
}

// Header is a header formula: a name and a value with {!…} merge formulas.
type Header struct {
	Name, Value string
	Sequence    int
}

// ExternalCredential is an External Credential row with its parameters.
type ExternalCredential struct {
	ID, Name, Protocol string
	Revision           int64
	Parameters         []Parameter
}

// Parameter is an External Credential parameter. Sequence orders the
// AuthHeader parameters.
type Parameter struct {
	Type, Name, Value string
	Sequence          int
}

// Principal is a principal row.
type Principal struct{ ID, Name string }

// OpenSecret is an opened secret. Value is cleared by Loaded.Clear.
type OpenSecret struct {
	ID, Name  string
	ChangedAt time.Time
	Value     []byte
}

// String keeps the value out of formatted output.
func (OpenSecret) String() string { return "callout.OpenSecret(redacted)" }

// GoString keeps the value out of %#v output.
func (OpenSecret) GoString() string { return "callout.OpenSecret(redacted)" }

// Clear zeroes every secret value in place.
func (l *Loaded) Clear() {
	if l == nil {
		return
	}
	for i := range l.Secrets {
		clear(l.Secrets[i].Value)
	}
}

// secret returns the value of the secret named name, in any ASCII case.
func (l *Loaded) secret(name string) ([]byte, bool) {
	for _, s := range l.Secrets {
		if foldEqual(s.Name, name) {
			return s.Value, true
		}
	}
	return nil, false
}

// params returns the External Credential's parameters of type typ, in order.
func (l *Loaded) params(typ string) []Parameter {
	if l.External == nil {
		return nil
	}
	var out []Parameter
	for _, p := range l.External.Parameters {
		if p.Type == typ {
			out = append(out, p)
		}
	}
	return out
}

// foldEqual compares two names, folding A to Z only, as the credential
// tables' unique indexes do (lower(name COLLATE "C")).
func foldEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		if asciiLower(a[i]) != asciiLower(b[i]) {
			return false
		}
	}
	return true
}

func asciiLower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func foldKey(s string) string {
	b := []byte(s)
	for i := range b {
		b[i] = asciiLower(b[i])
	}
	return string(b)
}
