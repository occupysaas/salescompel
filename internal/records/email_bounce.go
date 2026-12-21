package records

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// EmailBounce is a delivery report for mail sent to Address. PersonID, a
// Contact or Lead, and EmailMessageID may be "". Hard says that the address
// takes no mail; At and Reason belong to it.
type EmailBounce struct {
	PersonID, EmailMessageID, Address string
	Hard                              bool
	At                                time.Time
	Reason                            string
}

// MarkBounced marks the logged message and, for a hard bounce, the person if
// their Email is still the address the mail went to (Plan 80, D80-11). It
// reports whether it marked anything: a deleted record is skipped. It runs as
// the system. No user made the change, so validation rules, triggers and
// flows don't run, and a sent message stays read-only for everyone else.
func (t *Tx) MarkBounced(ctx context.Context, b EmailBounce) (bool, error) {
	ctx = context.WithValue(ctx, systemWriteKey{}, true)
	marked := false
	// The RelatedTo record before the person and the message: its delete locks
	// it first, then the others in either order. The person before the message,
	// as the cascade of the delete of the person's Account locks them.
	if b.EmailMessageID != "" {
		var related *string
		err := t.db.QueryRow(ctx, "SELECT related_to_id FROM public.email_messages WHERE tenant_id=$1 AND id=$2", t.principal.Tenant, b.EmailMessageID).Scan(&related)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, dbError(err)
		}
		if err = lockRelatedTo(ctx, t.db, t.principal, related); err != nil {
			return false, err
		}
	}
	if b.Hard && b.PersonID != "" {
		object, err := bouncePerson(t.principal, b.PersonID)
		if err != nil {
			return false, err
		}
		var email *string
		err = t.db.QueryRow(ctx, "SELECT email FROM "+table(t.principal, object)+" WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", t.principal.Tenant, b.PersonID).Scan(&email)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, dbError(err)
		}
		if err == nil && email != nil && strings.EqualFold(*email, b.Address) {
			if err = updateRecord(ctx, t.db, t.principal, maskSystemUpdate, object, b.PersonID, nil, map[string]any{
				"email_bounced_date": b.At, "email_bounced_reason": b.Reason,
			}); err != nil {
				return false, err
			}
			marked = true
		}
	}
	if b.EmailMessageID == "" {
		return marked, nil
	}
	var id string
	err := t.db.QueryRow(ctx, "SELECT id FROM public.email_messages WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", t.principal.Tenant, b.EmailMessageID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return marked, nil
	}
	if err != nil {
		return false, dbError(err)
	}
	return true, updateRecord(ctx, t.db, t.principal, maskSystemUpdate, "EmailMessage", id, nil, map[string]any{"is_bounced": true})
}

// bouncePerson is the object of a bounce's person.
func bouncePerson(p Principal, id string) (string, error) {
	for _, object := range []string{"Contact", "Lead"} {
		if _, err := normalizeID(p, object, id); err == nil {
			return object, nil
		}
	}
	return "", errors.New("the person of a bounce is neither a contact nor a lead")
}

// copyOptOut opts the Contact made from an opted-out Lead out as well, whatever
// the converting user may see or edit: losing it would mail someone who opted
// out (D80-15). The caller holds the Lead's row lock.
func (t *Tx) copyOptOut(ctx context.Context, lead, contact string) error {
	var out bool
	if err := t.db.QueryRow(ctx, "SELECT has_opted_out_of_email FROM public.leads WHERE tenant_id=$1 AND id=$2", t.principal.Tenant, lead).Scan(&out); err != nil || !out {
		return dbError(err)
	}
	return updateRecord(ctx, t.db, t.principal, maskSystemUpdate, "Contact", contact, nil, map[string]any{"has_opted_out_of_email": true})
}
