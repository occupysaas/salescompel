package platform

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/mail"
	"salescompel/internal/mail/bounce"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// SetBounceBase configures the bounce address. Without one no message is
// tracked.
func (s *Store) SetBounceBase(b bounce.Base) { s.bounces = b }

// returnAddress is the one-time return address of m, "" when m isn't tracked:
// only a message with exactly one recipient is, and only when it is logged as
// message or goes to the Email of the Contact or Lead it was sent to (D80-09).
// The person counts only when p can read that Email.
func (s *Store) returnAddress(ctx context.Context, p Principal, in emailInput, m mail.Message, message string) (string, error) {
	if !s.bounces.Set() || len(m.To)+len(m.Cc)+len(m.Bcc) != 1 {
		return "", nil
	}
	target, err := s.bounceTarget(ctx, p, in, m, message)
	if err != nil {
		return "", err
	}
	return s.bounces.Mint(ctx, s.tx, p.Tenant, target)
}

// bounceTarget is what a delivery report on m, sent to one address, marks.
func (s *Store) bounceTarget(ctx context.Context, p Principal, in emailInput, m mail.Message, message string) (bounce.Target, error) {
	target := bounce.Target{Address: slices.Concat(m.To, m.Cc, m.Bcc)[0], EmailMessageID: message}
	if object, _ := objectOf(p, in.RecipientID); object == "Contact" || object == "Lead" {
		email, err := recipientAddress(ctx, s.recordTx(p), p, in.RecipientID)
		if err != nil {
			return target, err
		}
		if email != "" && strings.EqualFold(email, target.Address) {
			if target.PersonID, err = recordid.Normalize("", in.RecipientID); err != nil {
				return target, err
			}
		}
	}
	return target, nil
}

// BounceResult is what became of a delivery report.
type BounceResult int

const (
	BounceNothing BounceResult = iota // not a failure, a used token, or nothing left to mark
	BounceApplied
	BounceUnknown // no such organization or token, at least not yet
)

// BounceKeys finds the tenant of a bounce key during one round of the mailbox.
// email_settings has forced row-level security, so every tenant's key is read
// in that tenant's own scope. Whatever keys arrive, that happens at most twice.
type BounceKeys struct {
	pool    *pgxpool.Pool
	loads   int
	tenants map[string]string
}

// BounceKeys is an empty map for a new round.
func (s *Store) BounceKeys() *BounceKeys { return &BounceKeys{pool: s.pool} }

// tenant is the key's tenant, "" when there is none.
func (k *BounceKeys) tenant(ctx context.Context, key string) (string, error) {
	if k.loads == 0 {
		if err := k.load(ctx); err != nil {
			return "", err
		}
	}
	if k.tenants[key] == "" && k.loads == 1 {
		if err := k.load(ctx); err != nil {
			return "", err
		}
	}
	return k.tenants[key], nil
}

func (k *BounceKeys) load(ctx context.Context) error {
	found := map[string]string{}
	err := pgx.BeginTxFunc(ctx, k.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		tenants, err := bounceTenants(ctx, tx)
		if err != nil {
			return err
		}
		var b pgx.Batch
		for _, tenant := range tenants {
			b.Queue("SELECT set_config('salescompel.tenant_id',$1,true)", tenant)
			b.Queue("SELECT bounce_key FROM sc_flow.email_settings WHERE tenant_id=$1", tenant).Query(func(rows pgx.Rows) error {
				keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
				for _, key := range keys {
					found[key] = tenant
				}
				return err
			})
		}
		return tx.SendBatch(ctx, &b).Close()
	})
	if err != nil {
		return err
	}
	k.tenants = found
	k.loads++
	return nil
}

// ApplyBounce marks what a delivery report names, in one transaction with the
// use of its token (D80-11). After an error nothing is stored and the report
// can be applied again.
func (s *Store) ApplyBounce(ctx context.Context, keys *BounceKeys, r bounce.Report, now time.Time) (BounceResult, error) {
	if r.Kind == bounce.None || r.Token == "" {
		return BounceNothing, nil
	}
	tenant, err := keys.tenant(ctx, r.OrgKey)
	if err != nil {
		return BounceNothing, err
	}
	if tenant == "" {
		return BounceUnknown, nil
	}
	result := BounceUnknown
	// A provisioned principal has no user: the writes are the default owner's.
	err = s.within(ctx, Principal{Tenant: tenant, Role: "admin"}, func(s *Store, p Principal) error {
		target, known, fresh, err := bounce.Redeem(ctx, s.tx, tenant, r.Token, now)
		if err != nil || !known {
			return err
		}
		result = BounceNothing
		if !fresh {
			return nil
		}
		// Another recipient is one that the person's server forwarded the mail
		// to: that says nothing about their own address. A report that names
		// no recipient doesn't say whose address failed, so it is soft (D80-10).
		hard := r.Kind == bounce.Hard && r.Recipient != "" && strings.EqualFold(r.Recipient, target.Address)
		marked, err := s.recordTx(p).MarkBounced(ctx, records.EmailBounce{
			PersonID: target.PersonID, EmailMessageID: target.EmailMessageID, Address: target.Address,
			Hard: hard, At: now, Reason: r.Reason,
		})
		if marked {
			result = BounceApplied
		}
		return err
	})
	if err != nil {
		return BounceNothing, err
	}
	return result, nil
}
