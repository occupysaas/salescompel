package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/jsonstrict"
)

// Secret writes of the credential Setup endpoints. The body is an object of
// secret name to value (set or replace) or null (clear). The records
// transaction takes credentials.Lock, finds the owner, checks every name and
// the owner, and bumps the revisions; the identity transaction then writes
// the secrets from inside it, so a failure there rolls the records side back.

const maxSecretBytes = 8192

// secretEntry is one name of a secret body. value is nil to clear.
type secretEntry struct {
	name  string
	value []byte
	clear bool
}

func clearEntries(entries []secretEntry) {
	for i := range entries {
		clear(entries[i].value)
	}
}

// readSecretBody reads the body with the 1 MiB limit and jsonstrict, and
// lists its members in order, exact duplicates included.
func readSecretBody(r *http.Request) ([]secretEntry, error) {
	raw, e := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	defer clear(raw)
	bad := invalid("JSON_PARSER_ERROR", "Expected a JSON object")
	var values map[string]*string
	if e != nil || len(raw) > 1<<20 || jsonstrict.Decode(raw, &values) != nil || values == nil {
		return nil, bad
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, bad
	}
	var entries []secretEntry
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		var skip json.RawMessage
		if err != nil || !ok || dec.Decode(&skip) != nil {
			clearEntries(entries)
			return nil, bad
		}
		entry := secretEntry{name: key, clear: values[key] == nil}
		if !entry.clear {
			entry.value = []byte(*values[key])
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func secretRefused(format string, args ...any) error {
	return invalid("FIELD_INTEGRITY_EXCEPTION", fmt.Sprintf(format, args...))
}

// checkSecretEntries refuses a count outside 1 to 50, a duplicate name in
// any case and an empty or too long value. Messages name the secret only.
func checkSecretEntries(entries []secretEntry) error {
	if len(entries) < 1 || len(entries) > 50 {
		return secretRefused("Send 1 to 50 secrets.")
	}
	seen := map[string]bool{}
	for _, e := range entries {
		key := credentials.FoldName(e.name)
		if seen[key] {
			return secretRefused("Duplicate secret %q.", e.name)
		}
		seen[key] = true
		if !e.clear && len(e.value) == 0 {
			return secretRefused("Secret %q needs a value; send null to clear it.", e.name)
		}
		if len(e.value) > maxSecretBytes {
			return secretRefused("Secret %q is longer than %d bytes.", e.name, maxSecretBytes)
		}
	}
	return nil
}

// fixedSecrets are the secret names of each protocol, by folded name, with
// the spelling they are stored under.
var fixedSecrets = map[string]map[string]string{
	"LegacyPassword":             {"password": "Password"},
	credentials.Basic:            {"username": "Username", "password": "Password"},
	credentials.Oauth:            {"clientid": "ClientId", "clientsecret": "ClientSecret"},
	credentials.NoAuthentication: {},
}

// secretName returns the stored spelling of name for a credential of
// protocol, or a refusal. Custom takes any name of the parser's rule that no
// AuthParameter of the credential uses.
func secretName(protocol, name string, params []credentials.Parameter) (string, error) {
	if protocol == credentials.Custom {
		if !credentials.ValidParameterName(name) {
			return "", secretRefused("Invalid secret name %q: use letters, digits and underscores, starting with a letter.", name)
		}
		for _, p := range params {
			if p.Type == credentials.AuthParameter && credentials.FoldName(p.Name) == credentials.FoldName(name) {
				return "", secretRefused("Secret %q has the name of an AuthParameter of this credential.", name)
			}
		}
		return name, nil
	}
	if spelled, ok := fixedSecrets[protocol][credentials.FoldName(name)]; ok {
		return spelled, nil
	}
	return "", secretRefused("Secret %q is not a secret of this credential.", name)
}

// secretFailure maps an identity-side error to a fixed answer.
func secretFailure(err error) error {
	switch {
	case errors.Is(err, credkeys.ErrNoKey):
		return invalid("FIELD_INTEGRITY_EXCEPTION", credkeys.ErrNoKey.Error())
	case errors.Is(err, credentials.ErrSecretOwner):
		return credentialNotFound("Credential")
	}
	return problem(500, "UNKNOWN_EXCEPTION", msgSecretNotSaved)
}

// writeSecrets sets or clears secrets of a Legacy Named Credential
// (principal "") or of an External Credential's principal.
func writeSecrets(ctx context.Context, s *Store, p Principal, r *http.Request, external bool, credential, principal string) (any, error) {
	entries, err := readSecretBody(r)
	if err != nil {
		return nil, err
	}
	defer clearEntries(entries)
	if err := checkSecretEntries(entries); err != nil {
		return nil, err
	}
	err = s.within(ctx, p, func(sc *Store, p Principal) error {
		tx := sc.tx
		if err := credentials.Lock(ctx, tx, p.Tenant); err != nil {
			return err
		}
		var table, rowID, ownerID, protocol string
		var kind credkeys.OwnerKind
		var params []credentials.Parameter
		if external {
			rows, err := credentials.ListExternal(ctx, tx, p.Tenant, credential)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return credentialNotFound("External Credential")
			}
			pr, ok := rows[0].Principal(principal)
			if !ok {
				return credentialNotFound("Principal")
			}
			table, rowID, ownerID, kind = "external_credentials", rows[0].ID, pr.ID, credkeys.OwnerPrincipal
			protocol, params, credential = rows[0].Protocol, rows[0].Parameters, rows[0].Name
		} else {
			rows, err := credentials.ListNamed(ctx, tx, p.Tenant, credential)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return credentialNotFound("Named Credential")
			}
			table, rowID, ownerID, kind = "named_credentials", rows[0].ID, rows[0].ID, credkeys.OwnerNamedCredential
			protocol, credential = credentials.NoAuthentication, rows[0].Name
			if legacyPassword(rows[0].Kind, rows[0].Protocol) {
				protocol = "LegacyPassword"
			}
		}
		credentialKind := "NamedCredential"
		if external {
			credentialKind = "ExternalCredential"
		}
		if err := refusePendingChange(ctx, tx, p.Tenant, credentialKind, credential); err != nil {
			return err
		}
		owners := make([]credkeys.Owner, len(entries))
		for i, e := range entries {
			name, err := secretName(protocol, e.name, params)
			if err != nil {
				return err
			}
			owners[i] = credkeys.Owner{Tenant: p.Tenant, Kind: kind, ID: ownerID, Name: name}
		}
		for _, o := range owners {
			if err := credentials.CheckOwner(ctx, tx, o); err != nil {
				return secretFailure(err)
			}
		}
		if err := credentials.BumpRevision(ctx, tx, table, p.Tenant, rowID); err != nil {
			return err
		}
		if err := bumpCredentialSetup(ctx, tx, p.Tenant); err != nil {
			return err
		}
		// PutSecretChecked's precondition holds: this transaction holds
		// Lock and CheckOwner passed for every owner in it.
		err := sc.identityWithin(ctx, p.Tenant, func(itx pgx.Tx) error {
			for i, e := range entries {
				if e.clear {
					if _, err := credentials.DeleteSecret(ctx, itx, owners[i]); err != nil {
						return err
					}
					continue
				}
				_, err := credentials.PutSecretChecked(ctx, itx, sc.keys, owners[i], p.User, e.value)
				clear(e.value)
				if err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return secretFailure(err)
		}
		if sc.afterCredentialSecrets != nil {
			sc.afterCredentialSecrets()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return credentialViews(ctx, s, p, external, credential, true)
}
