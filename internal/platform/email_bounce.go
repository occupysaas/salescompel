package platform

import (
	"context"
	"slices"
	"strings"

	"salescompel/internal/mail"
	"salescompel/internal/mail/bounce"
	"salescompel/internal/recordid"
)

// SetBounceBase configures the bounce address. Without one no message is
// tracked.
func (s *Store) SetBounceBase(b bounce.Base) { s.bounces = b }

// returnAddress is the one-time return address of m, "" when m isn't tracked:
// only a message with exactly one recipient is, and only when it is logged as
// message or goes to the Email of the Contact or Lead it was sent to (D80-09).
// The person counts only when p can read that Email.
func (s *Store) returnAddress(ctx context.Context, p Principal, in emailInput, m mail.Message, message string) (string, error) {
	recipients := slices.Concat(m.To, m.Cc, m.Bcc)
	if !s.bounces.Set() || len(recipients) != 1 {
		return "", nil
	}
	target := bounce.Target{Address: recipients[0], EmailMessageID: message}
	if object, _ := objectOf(p, in.RecipientID); object == "Contact" || object == "Lead" {
		email, err := recipientAddress(ctx, s.recordTx(p), p, in.RecipientID)
		if err != nil {
			return "", err
		}
		if email != "" && strings.EqualFold(email, target.Address) {
			if target.PersonID, err = recordid.Normalize("", in.RecipientID); err != nil {
				return "", err
			}
		}
	}
	return s.bounces.Mint(ctx, s.tx, p.Tenant, target)
}
