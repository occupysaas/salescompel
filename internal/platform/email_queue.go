package platform

import (
	"context"
	"time"

	"salescompel/internal/mail"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// emailQueueBytes is the most file bytes an email sends within its request.
// Encoded, 3 MiB is about 4.3 MB: a relay that takes 3 Mbit/s fits it in the
// request's 15 seconds. The mail workers send a larger email.
const emailQueueBytes = 3 << 20

func attachedBytes(files []mail.Attachment) (n int) {
	for _, f := range files {
		n += len(f.Data)
	}
	return n
}

// queueEmail stores m for the mail workers in the transaction that logs it.
// message is the logged EmailMessage, or "".
func (s *Store) queueEmail(ctx context.Context, p Principal, in emailInput, m mail.Message, message string, recipients int, now time.Time) error {
	person := ""
	if recipients == 1 {
		target, err := s.bounceTarget(ctx, p, in, m, message)
		if err != nil {
			return err
		}
		person = target.PersonID
	}
	id, err := recordid.New("0EO")
	if err != nil {
		return err
	}
	_, err = s.tx.Exec(ctx, `INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,message,recipients,person_id,email_message_id,due_at,created_at,updated_at)
 VALUES($1,$2,'single',$3,$4,nullif($5,''),nullif($6,''),$7,$7,$7)`, p.Tenant, id, m, recipients, person, message, now)
	return err
}

// markUndelivered sets IsBounced on the logged email of a queued message that
// will not be sent. The person's address isn't at fault, so it stays usable.
func (s *Store) markUndelivered(ctx context.Context, tenant, message, category string, now time.Time) error {
	return s.within(ctx, Principal{Tenant: tenant, Role: "admin"}, func(s *Store, p Principal) error {
		_, err := s.recordTx(p).MarkBounced(ctx, records.EmailBounce{EmailMessageID: message, At: now, Reason: category})
		return err
	})
}
