package metadeploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/credentials"
	"salescompel/internal/mdapi"
)

// Retrieve of Named and External Credentials is generated from their tables
// merged with the stripped remainder (D104-25), so a Setup change shows up
// and no secret can: the tables hold none. A component stored before Plan
// 104 and not yet converted (Task 10) is returned without its secret
// elements.

// credentialContent is generate's result for a Named or External
// Credential.
func credentialContent(ctx context.Context, tx pgx.Tx, tenant string, p mdapi.FileProperties) ([]byte, error) {
	var live *mdapi.Node
	if p.Type == "NamedCredential" {
		nc, err := credentials.ReadNamed(ctx, tx, tenant, p.FullName)
		if err != nil || nc == nil {
			return storedCredential(ctx, tx, tenant, p, err)
		}
		live = namedNode(nc)
	} else {
		ec, err := credentials.ReadExternal(ctx, tx, tenant, p.FullName)
		if err != nil || ec == nil {
			return storedCredential(ctx, tx, tenant, p, err)
		}
		live = externalNode(ec)
	}
	r, err := remainder(ctx, tx, tenant, p.Type, p.FullName)
	if err != nil {
		return nil, err
	}
	if r != nil {
		// The remainder holds only elements the parser doesn't know, so it
		// never repeats a live one. checkKept refuses a URL secret in it; a
		// row that holds one anyway loses it, as a stored file does.
		r = credentials.Redacted(r)
		live.Attr = r.Attr
		live.Children = append(live.Children, r.Children...)
	}
	// Elements in name order, as a retrieve from Salesforce writes them.
	slices.SortStableFunc(live.Children, func(a, b *mdapi.Node) int {
		switch {
		case a.Name < b.Name:
			return -1
		case a.Name > b.Name:
			return 1
		}
		return 0
	})
	// Only the endpoint (credentials.parseLegacy), the Url parameter
	// (parseNamedParameters) and AuthProviderUrl (parseExternalParameters)
	// passed checkURL. The other modelled values (description, label,
	// username, AuthParameter, header and namespace parameter values, a
	// principal's permission set) are returned as deployed, by design: only
	// secret elements are write-only.
	return credentials.WithoutSecrets(live).Marshal(), nil
}

// storedCredential returns a component stored before Plan 104 without its
// secret elements and URL secrets (credentials.Redacted). A file that can't
// be read fails the retrieve with a message that quotes nothing of it.
func storedCredential(ctx context.Context, tx pgx.Tx, tenant string, p mdapi.FileProperties, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	var raw []byte
	err = tx.QueryRow(ctx, "select content from sc_setup.metadata_components where tenant_id=$1 and type=$2 and full_name=$3", tenant, p.Type, p.FullName).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("missing stored component %s", p.FullName)
	}
	if err != nil {
		return nil, err
	}
	n, err := mdapi.ParseTree(p.FileName, raw)
	if err != nil {
		return nil, fmt.Errorf("stored %s %s could not be read", p.Type, p.FullName)
	}
	return credentials.Redacted(n).Marshal(), nil
}

func text(name, value string) *mdapi.Node { return &mdapi.Node{Name: name, Text: value} }

func optional(n *mdapi.Node, name, value string) {
	if value != "" {
		n.Children = append(n.Children, text(name, value))
	}
}

// namedNode writes a Named Credential's kept fields. A SecuredEndpoint's
// Url and Authentication parameters are named after their type, as the
// documented examples write them (assumed); the names a deploy sent are not
// kept.
func namedNode(nc *credentials.NamedCredential) *mdapi.Node {
	n := &mdapi.Node{Name: "NamedCredential"}
	n.Children = append(n.Children,
		text("allowMergeFieldsInBody", strconv.FormatBool(nc.AllowMergeFieldsInBody)),
		text("allowMergeFieldsInHeader", strconv.FormatBool(nc.AllowMergeFieldsInHeader)),
		text("calloutStatus", nc.CalloutStatus))
	optional(n, "description", nc.Description)
	n.Children = append(n.Children,
		text("generateAuthorizationHeader", strconv.FormatBool(nc.GenerateAuthorizationHeader)),
		text("label", nc.Label),
		text("namedCredentialType", nc.Kind))
	if nc.Kind == credentials.Legacy {
		n.Children = append(n.Children, text("endpoint", nc.URL), text("principalType", nc.PrincipalType), text("protocol", nc.Protocol))
		optional(n, "username", nc.Username)
		return n
	}
	// param writes one parameter; external, value and seq are left out
	// when empty.
	param := func(typ, name, external, value, seq string) {
		p := &mdapi.Node{Name: "namedCredentialParameters"}
		optional(p, "externalCredential", external)
		p.Children = append(p.Children, text("parameterName", name), text("parameterType", typ))
		optional(p, "parameterValue", value)
		optional(p, "sequenceNumber", seq)
		n.Children = append(n.Children, p)
	}
	param("Url", "Url", "", nc.URL, "")
	param("Authentication", "ExternalCredential", nc.ExternalCredential, "", "")
	for _, h := range nc.Headers {
		param("HttpHeader", h.Name, "", h.Value, strconv.Itoa(h.Sequence))
	}
	for _, typ := range slices.Sorted(maps.Keys(nc.Namespaces)) {
		param(typ, typ, "", nc.Namespaces[typ], "")
	}
	return n
}

// externalNode writes an External Credential: its kept parameters, then its
// principals.
func externalNode(ec *credentials.ExternalCredential) *mdapi.Node {
	n := &mdapi.Node{Name: "ExternalCredential"}
	n.Children = append(n.Children, text("authenticationProtocol", ec.Protocol))
	optional(n, "description", ec.Description)
	for _, p := range ec.Parameters {
		e := &mdapi.Node{Name: "externalCredentialParameters"}
		e.Children = append(e.Children, text("parameterName", p.Name), text("parameterType", p.Type))
		optional(e, "parameterValue", p.Value)
		if p.Sequence != nil {
			e.Children = append(e.Children, text("sequenceNumber", strconv.Itoa(*p.Sequence)))
		}
		n.Children = append(n.Children, e)
	}
	for _, p := range ec.Principals {
		e := &mdapi.Node{Name: "externalCredentialParameters"}
		e.Children = append(e.Children, text("parameterName", p.Name), text("parameterType", "NamedPrincipal"))
		optional(e, "principal", p.PermissionSet)
		e.Children = append(e.Children, text("sequenceNumber", strconv.Itoa(p.Sequence)))
		n.Children = append(n.Children, e)
	}
	n.Children = append(n.Children, text("label", ec.Label))
	return n
}

// CredentialFacts is what the dry run reports of a Named or External
// Credential (D104-11), read before Check strips the component.
type CredentialFacts struct {
	// Refusal is the parser's refusal, "" when the file is accepted. It
	// never holds a secret (D104-09).
	Refusal string
	// Unsupported is set when Refusal refuses a part SalesCompel doesn't
	// build, not an invalid file.
	Unsupported bool
	// SecretsNeeded is set for an accepted credential whose secrets must be
	// entered in Setup.
	SecretsNeeded bool
}

// CheckCredential reads c, a NamedCredential or ExternalCredential, for the
// dry run. It returns nil for other types and for a file that could not be
// read.
func CheckCredential(c mdapi.Component) *CredentialFacts {
	if !credentialType(c.Type) || c.Node == nil {
		return nil
	}
	if c.Type == "NamedCredential" {
		nc, secrets, _, err := credentials.ParseNamedCredential(c.FullName, c.Node)
		if err != nil {
			return refusedFacts(err)
		}
		return &CredentialFacts{SecretsNeeded: nc.Kind == credentials.Legacy && nc.Protocol == "Password" && len(secrets) == 0}
	}
	ec, _, err := credentials.ParseExternalCredential(c.FullName, c.Node)
	if err != nil {
		return refusedFacts(err)
	}
	// Basic and Oauth principals need a username and password or a client
	// id and secret; a Custom principal its own parameters.
	needs := ec.Protocol == credentials.Basic || ec.Protocol == credentials.Oauth || ec.Protocol == credentials.Custom && len(ec.Principals) > 0
	return &CredentialFacts{SecretsNeeded: needs}
}

func refusedFacts(err error) *CredentialFacts {
	var r *credentials.Refusal
	return &CredentialFacts{Refusal: refusalText(err), Unsupported: errors.As(err, &r) && r.Unsupported()}
}

// credentialFile reports a file the dry run strips for certain: one a
// credential component (or a failed one) came from, or one in a credential
// folder in any case.
func credentialFile(name string, fromCredential map[string]bool) bool {
	dir := strings.ToLower(path.Base(path.Dir(name)))
	return fromCredential[name] || dir == "namedcredentials" || dir == "externalcredentials"
}

// mentionsCredential reports bytes that may hold a credential file elsewhere:
// they name a credential root element.
func mentionsCredential(raw []byte) bool {
	return bytes.Contains(raw, []byte("NamedCredential")) || bytes.Contains(raw, []byte("ExternalCredential"))
}

// stripCheckedCredentials reads each credential's facts and then drops its
// secret elements and URL secrets (credentials.Redacted) from the component
// and from every credential file (credentialFile), or any file whose root is
// a credential, so nothing a dry run keeps holds a sent password. A file
// that may be a credential and can't be read is dropped; any other file
// stays byte for byte.
func stripCheckedCredentials(cs []Checked, files map[string][]byte) {
	fromCredential := map[string]bool{}
	for i := range cs {
		c := &cs[i]
		if !credentialType(c.Component.Type) {
			continue
		}
		fromCredential[c.Component.FileName] = true
		c.Credential = CheckCredential(c.Component)
		c.Component.Node = credentials.Redacted(c.Component.Node)
	}
	for name, raw := range files {
		certain := credentialFile(name, fromCredential)
		if !certain && !mentionsCredential(raw) {
			continue
		}
		n, err := mdapi.ParseTree(name, raw)
		if err != nil {
			delete(files, name)
			continue
		}
		if certain || n.Name == "NamedCredential" || n.Name == "ExternalCredential" {
			files[name] = credentials.Redacted(n).Marshal()
		}
	}
}

// AccessNotApplied lists the warnings of a permission set or profile for
// principal access entries that were dropped because their External
// Credential is absent (D104-08); the dry run reports each.
func AccessNotApplied(ms []mdapi.DeployMessage) []string {
	var out []string
	for _, m := range ms {
		if m.Success && m.ProblemType == "Warning" && strings.HasPrefix(m.Problem, accessTag+" ") {
			out = append(out, m.Problem)
		}
	}
	return out
}
