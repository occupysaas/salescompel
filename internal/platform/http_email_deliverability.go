package platform

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// emailDeliverabilityInput is the body of a PUT.
type emailDeliverabilityInput struct {
	AccessLevel string `json:"accessLevel"`
}

// emailDeliverability is the organization's email access level, and whether
// the operator set up a mailbox for bounces.
type emailDeliverability struct {
	AccessLevel   string `json:"accessLevel"`
	BounceMailbox bool   `json:"bounceMailbox"`
}

// serveEmailDeliverability is candidate/emailDeliverability: which email may
// leave the organization (Plan 80, D80-06).
func serveEmailDeliverability(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string, bounceMailbox bool) {
	if !flowLogAccess(p, w, rest, 0) || !method(w, r, "GET", "PUT") {
		return
	}
	ctx := r.Context()
	out := emailDeliverability{BounceMailbox: bounceMailbox}
	var err error
	if r.Method == "GET" {
		err = readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT access_level FROM sc_flow.email_settings WHERE tenant_id=$1", p.Tenant).Scan(&out.AccessLevel)
		})
	} else {
		var in emailDeliverabilityInput
		if err = readRuleBody(r, &in); err == nil && !slices.Contains(metadata.EmailAccessLevels, in.AccessLevel) {
			err = invalid("INVALID_INPUT", "accessLevel must be none, system or all")
		}
		if err == nil {
			out.AccessLevel = in.AccessLevel
			err = setEmailAccess(ctx, s, p, in.AccessLevel)
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func setEmailAccess(ctx context.Context, s *Store, p Principal, level string) error {
	return s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) error {
		tag, err := sc.tx.Exec(ctx, "UPDATE sc_flow.email_settings SET access_level=$2 WHERE tenant_id=$1", p.Tenant, level)
		if err == nil && tag.RowsAffected() != 1 {
			err = errors.New("the tenant has no email settings")
		}
		return err
	})
}
