package outbox

import (
	"context"
	"encoding/json"
	"log"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mail"
	"salescompel/internal/mail/bounce"
)

// Single email (issue 178): an email whose attachments are too large for its
// request's time bound. Like list email it goes out at most once: whatever
// leaves its outcome open ends it as unknown.

// singleHandover mints the return address of a message to one recipient, in
// the authorizing transaction tx, as a send inside the request does.
func (w *Worker) singleHandover(ctx context.Context, tx pgx.Tx, tenant string, c *claimed) error {
	var m mail.Message
	if err := json.Unmarshal(c.message, &m); err != nil {
		return err
	}
	if !w.Bounces.Set() || len(m.To)+len(m.Cc)+len(m.Bcc) != 1 {
		return nil
	}
	var address string
	for _, list := range [][]string{m.To, m.Cc, m.Bcc} {
		if len(list) == 1 {
			address = list[0]
		}
	}
	var err error
	c.envelope, err = w.Bounces.Mint(ctx, tx, tenant, bounce.Target{Address: address, PersonID: c.person, EmailMessageID: c.logged})
	return err
}

// undelivered marks the logged email of c, unless the server may have taken
// the message. The row's failure is stored already, so an error is only logged.
func (w *Worker) undelivered(ctx context.Context, tenant string, c *claimed, category string) {
	if w.Undelivered == nil || c.logged == "" || category == categoryUnknown {
		return
	}
	if err := w.Undelivered(ctx, tenant, c.logged, category, w.now()); err != nil {
		log.Printf("mail worker %s: could not mark the log of email %s for tenant %s: %v", w.Name, c.id, tenant, err)
	}
}
