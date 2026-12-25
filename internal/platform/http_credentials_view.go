package platform

import (
	"context"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
)

// secretState says whether a secret is stored; never its value.
type secretState struct {
	Name string `json:"name"`
	Set  bool   `json:"set"`
}

type namedHeaderView struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Sequence int    `json:"sequence"`
}

type namedView struct {
	Name                        string            `json:"name"`
	Label                       string            `json:"label"`
	Description                 string            `json:"description"`
	Kind                        string            `json:"kind"`
	CalloutStatus               string            `json:"calloutStatus"`
	GenerateAuthorizationHeader bool              `json:"generateAuthorizationHeader"`
	AllowMergeFieldsInHeader    bool              `json:"allowMergeFieldsInHeader"`
	AllowMergeFieldsInBody      bool              `json:"allowMergeFieldsInBody"`
	URL                         string            `json:"url"`
	ExternalCredential          string            `json:"externalCredential"`
	Headers                     []namedHeaderView `json:"headers"`
	PrincipalType               string            `json:"principalType"`
	Protocol                    string            `json:"protocol"`
	Username                    string            `json:"username"`
	Revision                    int64             `json:"revision"`
	Secrets                     []secretState     `json:"secrets"`
}

type externalParamView struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	Sequence *int   `json:"sequence"`
}

type principalView struct {
	Name          string        `json:"name"`
	Sequence      int           `json:"sequence"`
	PermissionSet string        `json:"permissionSet"`
	Secrets       []secretState `json:"secrets"`
}

type externalView struct {
	Name        string              `json:"name"`
	Label       string              `json:"label"`
	Description string              `json:"description"`
	Protocol    string              `json:"protocol"`
	Parameters  []externalParamView `json:"parameters"`
	Principals  []principalView     `json:"principals"`
	Revision    int64               `json:"revision"`
	UsedBy      []string            `json:"usedBy"`
}

// legacyPassword reports a Named Credential whose secret is its password.
func legacyPassword(kind, protocol string) bool {
	return kind == credentials.Legacy && protocol == "Password"
}

func viewNamed(n credentials.NamedRow, names []string) namedView {
	v := namedView{Name: n.Name, Label: n.Label, Description: n.Description, Kind: n.Kind, CalloutStatus: n.CalloutStatus,
		GenerateAuthorizationHeader: n.GenerateAuthorizationHeader, AllowMergeFieldsInHeader: n.AllowMergeFieldsInHeader,
		AllowMergeFieldsInBody: n.AllowMergeFieldsInBody, URL: n.URL, ExternalCredential: n.ExternalCredential,
		Headers: []namedHeaderView{}, PrincipalType: n.PrincipalType, Protocol: n.Protocol, Username: n.Username,
		Revision: n.Revision, Secrets: []secretState{}}
	for _, h := range n.Headers {
		v.Headers = append(v.Headers, namedHeaderView{h.Name, h.Value, h.Sequence})
	}
	if legacyPassword(n.Kind, n.Protocol) {
		set := false
		for _, name := range names {
			set = set || credentials.FoldName(name) == "password"
		}
		v.Secrets = append(v.Secrets, secretState{"Password", set})
	}
	return v
}

func viewExternal(e credentials.ExternalRow, names map[string][]string) externalView {
	v := externalView{Name: e.Name, Label: e.Label, Description: e.Description, Protocol: e.Protocol,
		Parameters: []externalParamView{}, Principals: []principalView{}, Revision: e.Revision, UsedBy: []string{}}
	for _, x := range e.Parameters {
		v.Parameters = append(v.Parameters, externalParamView{x.Type, x.Name, x.Value, x.Sequence})
	}
	for _, x := range e.Principals {
		pv := principalView{Name: x.Name, Sequence: x.Sequence, PermissionSet: x.PermissionSet, Secrets: []secretState{}}
		for _, name := range names[x.ID] {
			pv.Secrets = append(pv.Secrets, secretState{name, true})
		}
		v.Principals = append(v.Principals, pv)
	}
	v.UsedBy = append(v.UsedBy, e.UsedBy...)
	return v
}

// credentialViews reads the credential named name (one) or every one: the
// rows in a read-only records transaction, then the secret names only in an
// identity transaction.
func credentialViews(ctx context.Context, s *Store, p Principal, external bool, name string, one bool) (any, error) {
	var named []credentials.NamedRow
	var ext []credentials.ExternalRow
	err := s.withinTx(ctx, p, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(sc *Store, p Principal) error {
		var e error
		if external {
			ext, e = credentials.ListExternal(ctx, sc.tx, p.Tenant, name)
		} else {
			named, e = credentials.ListNamed(ctx, sc.tx, p.Tenant, name)
		}
		return e
	})
	if err != nil {
		return nil, err
	}
	if one && len(named)+len(ext) == 0 {
		if external {
			return nil, credentialNotFound("External Credential")
		}
		return nil, credentialNotFound("Named Credential")
	}
	kind := credkeys.OwnerNamedCredential
	var owners []string
	if external {
		kind = credkeys.OwnerPrincipal
		for _, e := range ext {
			for _, x := range e.Principals {
				owners = append(owners, x.ID)
			}
		}
	} else {
		for _, n := range named {
			if legacyPassword(n.Kind, n.Protocol) {
				owners = append(owners, n.ID)
			}
		}
	}
	names := map[string][]string{}
	if len(owners) > 0 {
		if err := s.identityWithin(ctx, p.Tenant, func(tx pgx.Tx) error {
			var e error
			names, e = credentials.SecretNames(ctx, tx, p.Tenant, kind, owners)
			return e
		}); err != nil {
			return nil, problem(500, "UNKNOWN_EXCEPTION", msgNotRead)
		}
	}
	if external {
		views := make([]externalView, 0, len(ext))
		for _, e := range ext {
			views = append(views, viewExternal(e, names))
		}
		if one {
			return views[0], nil
		}
		return views, nil
	}
	views := make([]namedView, 0, len(named))
	for _, n := range named {
		views = append(views, viewNamed(n, names[n.ID]))
	}
	if one {
		return views[0], nil
	}
	return views, nil
}
