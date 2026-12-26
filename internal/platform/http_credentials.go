package platform

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/mdapi"
)

// Setup endpoints of Named and External Credentials (Plan 104 Task 14):
// candidate/namedCredentials and candidate/externalCredentials. Every call
// needs Modify All Data. A body is checked by building the metadata tree a
// deploy would hold and parsing it, so deploy and Setup share their
// refusals. No answer and no error holds a secret: a secret is reported as
// set or not set only.

type namedHeaderBody struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Sequence *int   `json:"sequence"`
}

type namedBody struct {
	Name                        *string           `json:"name"`
	Label                       *string           `json:"label"`
	Description                 *string           `json:"description"`
	Kind                        *string           `json:"kind"`
	CalloutStatus               *string           `json:"calloutStatus"`
	GenerateAuthorizationHeader *bool             `json:"generateAuthorizationHeader"`
	AllowMergeFieldsInHeader    *bool             `json:"allowMergeFieldsInHeader"`
	AllowMergeFieldsInBody      *bool             `json:"allowMergeFieldsInBody"`
	URL                         *string           `json:"url"`
	ExternalCredential          *string           `json:"externalCredential"`
	Headers                     []namedHeaderBody `json:"headers"`
	PrincipalType               *string           `json:"principalType"`
	Protocol                    *string           `json:"protocol"`
	Username                    *string           `json:"username"`
	ConfirmProtocolChange       bool              `json:"confirmProtocolChange"`
}

type externalParamBody struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	Sequence *int   `json:"sequence"`
}

type principalBody struct {
	Name          string  `json:"name"`
	Sequence      *int    `json:"sequence"`
	PermissionSet *string `json:"permissionSet"`
}

type externalBody struct {
	Name                  *string             `json:"name"`
	Label                 *string             `json:"label"`
	Description           *string             `json:"description"`
	Protocol              *string             `json:"protocol"`
	Parameters            []externalParamBody `json:"parameters"`
	Principals            []principalBody     `json:"principals"`
	ConfirmProtocolChange bool                `json:"confirmProtocolChange"`
}

const (
	msgNoModifyAll     = "Modify All Data is required"
	msgNoRename        = "A credential cannot be renamed"
	msgPrincipalsApart = "Principals go in principals."
	msgClearPrincipals = "Changing the authentication protocol clears the secrets of every principal. Send confirmProtocolChange true to go on."
	msgClearPassword   = "Changing the type or protocol clears the stored password. Send confirmProtocolChange true to go on."
	msgClearDropped    = "Removing a principal clears its secrets. Send confirmProtocolChange true to go on."
	msgSecretNotSaved  = "The secret could not be saved."
	msgNotRead         = "The credentials could not be read."
)

func credentialNotFound(what string) error { return problem(404, "NOT_FOUND", what+" not found") }

func credentialPending(name string) error {
	return invalid("DUPLICATE_VALUE", name+" waits for conversion of credentials stored before this version; try again after the metadata worker has run.")
}

// refusePendingChange refuses to change a credential whose row stored before
// Plan 104 is still there: one converted without a key keeps its password in
// it. The next conversion writes that row again, which would undo the change
// or bring a deleted credential back (D104-50). The caller holds
// credentials.Lock, as the conversion does.
func refusePendingChange(ctx context.Context, tx pgx.Tx, tenant, kind, name string) error {
	pending, err := credentials.Pending(ctx, tx, tenant, kind, name)
	if err != nil || !pending {
		return err
	}
	return invalid("FIELD_INTEGRITY_EXCEPTION", name+" still has a password stored before this version, so it can't be changed yet. Set "+
		credkeys.EnvKeys+" or "+credkeys.EnvKeysFile+", restart the metadata worker and try again.")
}

// credentialRefusal turns a parser refusal into 400 FIELD_INTEGRITY_EXCEPTION.
func credentialRefusal(err error) error {
	var r *credentials.Refusal
	if errors.As(err, &r) {
		return invalid("FIELD_INTEGRITY_EXCEPTION", r.Message)
	}
	return err
}

func serveNamedCredentials(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	serveCredentials(s, p, w, r, parts, false)
}

func serveExternalCredentials(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	serveCredentials(s, p, w, r, parts, true)
}

func serveCredentials(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string, external bool) {
	if !p.Perms.System().ModifyAllData {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", msgNoModifyAll))
		return
	}
	for _, part := range parts {
		if part == "" {
			writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
			return
		}
	}
	ctx := r.Context()
	var out any
	status := 200
	var err error
	switch {
	case len(parts) == 0:
		if !method(w, r, "GET", "POST") {
			return
		}
		if r.Method == "GET" {
			out, err = credentialViews(ctx, s, p, external, "", false)
		} else if external {
			out, err = writeExternal(ctx, s, p, r, "")
			status = 201
		} else {
			out, err = writeNamed(ctx, s, p, r, "")
			status = 201
		}
	case len(parts) == 1:
		if !method(w, r, "GET", "PATCH", "DELETE") {
			return
		}
		switch {
		case r.Method == "GET":
			out, err = credentialViews(ctx, s, p, external, parts[0], true)
		case r.Method == "DELETE":
			err = deleteCredential(ctx, s, p, external, parts[0])
			status = 204
		case external:
			out, err = writeExternal(ctx, s, p, r, parts[0])
		default:
			out, err = writeNamed(ctx, s, p, r, parts[0])
		}
	case !external && len(parts) == 2 && parts[1] == "secrets",
		external && len(parts) == 4 && parts[1] == "principals" && parts[3] == "secrets":
		if !method(w, r, "PATCH") {
			return
		}
		principal := ""
		if external {
			principal = parts[2]
		}
		out, err = writeSecrets(ctx, s, p, r, external, parts[0], principal)
	default:
		err = problem(404, "NOT_FOUND", "The requested resource does not exist")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if status == 204 {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, status, out)
}

// textNode is an element holding text.
func textNode(name, text string) *mdapi.Node { return &mdapi.Node{Name: name, Text: text} }

func boolText(b bool) string { return strconv.FormatBool(b) }

// namedNode builds the NamedCredential tree a deploy file of b would hold.
// An omitted field is an omitted element, so the parser's default applies.
func namedNode(b *namedBody) *mdapi.Node {
	root := &mdapi.Node{Name: "NamedCredential"}
	add := func(name string, v *string) {
		if v != nil {
			root.Children = append(root.Children, textNode(name, *v))
		}
	}
	addBool := func(name string, v *bool) {
		if v != nil {
			root.Children = append(root.Children, textNode(name, boolText(*v)))
		}
	}
	add("label", b.Label)
	add("description", b.Description)
	add("namedCredentialType", b.Kind)
	add("calloutStatus", b.CalloutStatus)
	addBool("generateAuthorizationHeader", b.GenerateAuthorizationHeader)
	addBool("allowMergeFieldsInHeader", b.AllowMergeFieldsInHeader)
	addBool("allowMergeFieldsInBody", b.AllowMergeFieldsInBody)
	add("principalType", b.PrincipalType)
	add("protocol", b.Protocol)
	add("username", b.Username)
	param := func(children ...*mdapi.Node) {
		root.Children = append(root.Children, &mdapi.Node{Name: "namedCredentialParameters", Children: children})
	}
	// Without namedCredentialType the parser reads Legacy, whose URL is the
	// endpoint element.
	secured := b.Kind != nil && strings.TrimSpace(*b.Kind) == credentials.SecuredEndpoint
	if b.URL != nil {
		if secured {
			param(textNode("parameterName", "Url"), textNode("parameterType", "Url"), textNode("parameterValue", *b.URL))
		} else {
			add("endpoint", b.URL)
		}
	}
	if b.ExternalCredential != nil {
		param(textNode("parameterName", "Authentication"), textNode("parameterType", "Authentication"), textNode("externalCredential", *b.ExternalCredential))
	}
	for _, h := range b.Headers {
		children := []*mdapi.Node{textNode("parameterName", h.Name), textNode("parameterType", "HttpHeader"), textNode("parameterValue", h.Value)}
		if h.Sequence != nil {
			children = append(children, textNode("sequenceNumber", strconv.Itoa(*h.Sequence)))
		}
		param(children...)
	}
	return root
}

// externalNode builds the ExternalCredential tree a deploy file of b would
// hold. A principal type in parameters is refused: principals come from
// principals only.
func externalNode(b *externalBody) (*mdapi.Node, error) {
	root := &mdapi.Node{Name: "ExternalCredential"}
	for _, f := range []struct {
		name string
		v    *string
	}{{"label", b.Label}, {"description", b.Description}, {"authenticationProtocol", b.Protocol}} {
		if f.v != nil {
			root.Children = append(root.Children, textNode(f.name, *f.v))
		}
	}
	param := func(typ, name string, seq *int, extra ...*mdapi.Node) {
		children := append([]*mdapi.Node{textNode("parameterName", name), textNode("parameterType", typ)}, extra...)
		if seq != nil {
			children = append(children, textNode("sequenceNumber", strconv.Itoa(*seq)))
		}
		root.Children = append(root.Children, &mdapi.Node{Name: "externalCredentialParameters", Children: children})
	}
	for _, x := range b.Parameters {
		if strings.HasSuffix(credentials.FoldName(strings.TrimSpace(x.Type)), "principal") {
			return nil, invalid("FIELD_INTEGRITY_EXCEPTION", msgPrincipalsApart)
		}
		param(x.Type, x.Name, x.Sequence, textNode("parameterValue", x.Value))
	}
	for _, x := range b.Principals {
		var extra []*mdapi.Node
		if x.PermissionSet != nil {
			extra = append(extra, textNode("principal", *x.PermissionSet))
		}
		param("NamedPrincipal", x.Name, x.Sequence, extra...)
	}
	return root, nil
}
