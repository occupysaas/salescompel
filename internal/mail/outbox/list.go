package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mail"
	"salescompel/internal/mail/bounce"
	"salescompel/internal/mail/gate"
)

// List email (Plan 80, D80-19): a person gets at most one message. A list row
// is marked handed_at right before the transport gets it. From then on only a
// result the transport gave for certain decides; whatever leaves it open ends
// the person as unknown, and nothing is sent to them again.

// Preparer turns the pending people of a tenant's list emails into outbox
// rows, at most one person per call. It says whether it took a person.
type Preparer interface {
	PrepareListEmail(ctx context.Context, tenant string, now time.Time) (bool, error)
}

const (
	// categoryUnknown: the message may or may not have reached the server.
	categoryUnknown = "outcome unknown"
	// categorySkipped: the person may no longer get mail.
	categorySkipped = "recipient skipped"
)

// errListSkipped means that the handover check skipped the person and
// recorded it.
var errListSkipped = errors.New("list email recipient skipped")

// personTables holds the table of each object a list email goes to.
var personTables = map[string]string{"Contact": "public.contacts", "Lead": "public.leads"}

// prepare runs w.Prepare for tenant, when set, and turns a panic in it into an
// error. Only the panic's type is logged: its value could hold record data.
func (w *Worker) prepare(ctx context.Context, tenant string, now time.Time) (prepared bool, err error) {
	if w.Prepare == nil {
		return false, nil
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("mail worker %s: panic of type %T while preparing list email for tenant %s", w.Name, r, tenant)
			prepared, err = false, fmt.Errorf("list email preparation panicked: %T", r)
		}
	}()
	return w.Prepare.PrepareListEmail(ctx, tenant, now)
}

// onceFailure is the outcome of a failed send of a message that must not go
// out twice. A certain failure is retried as any other; an uncertain one is
// final and unknown.
func onceFailure(err error) (category string, final bool) {
	if mail.Uncertain(err) {
		return categoryUnknown, true
	}
	return mail.Category(err), false
}

// expireHanded ends one list row or single email whose lease ran out after its handover as
// unknown, in the claim's transaction tx. It says whether it found one.
func (w *Worker) expireHanded(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) (bool, error) {
	var c claimed
	err := tx.QueryRow(ctx, `WITH due AS (SELECT id FROM sc_flow.email_outbox WHERE tenant_id=$1 AND kind IN ('list','single') AND state='sending'
 AND lease_until<=$2 AND handed_at IS NOT NULL ORDER BY due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE sc_flow.email_outbox o SET state='failed',message=NULL,attempts=o.attempts+1,last_error=$3,lease_owner=NULL,lease_until=NULL,updated_at=$2
 FROM due d WHERE o.tenant_id=$1 AND o.id=d.id RETURNING o.id,o.kind,coalesce(o.list_email_id,''),coalesce(o.person_id,'')`, tenant, now, categoryUnknown).Scan(&c.id, &c.kind, &c.list, &c.person)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, w.logFailure(ctx, tx, tenant, &c, categoryUnknown, now)
}

// listHandover runs in the authorizing transaction tx of a list row. It reads
// the person's opt-out, bounce, Email and existence again; a person who may no
// longer get mail is skipped, and the row ends under this worker's lease.
// Queued mail stays charged (D80-18). Otherwise it mints the return address
// into c.envelope.
func (w *Worker) listHandover(ctx context.Context, tx pgx.Tx, tenant, token string, c *claimed) (skipped bool, err error) {
	var m mail.Message
	if err := json.Unmarshal(c.message, &m); err != nil || !listShape(c, m) {
		// deliver fails such a row for good before it authorizes it.
		return false, errors.New("list email: the message has not one recipient")
	}
	reason, err := listRecheck(ctx, tx, tenant, c, m.To[0])
	if err != nil {
		return false, err
	}
	if reason != "" {
		now := w.now()
		t, err := tx.Exec(ctx, `UPDATE sc_flow.email_outbox SET state='failed',message=NULL,last_error=$4,lease_owner=NULL,lease_until=NULL,updated_at=$5
 WHERE tenant_id=$1 AND id=$2 AND state='sending' AND lease_owner=$3 AND lease_until>$5`, tenant, c.id, token, categorySkipped, now)
		if err == nil && t.RowsAffected() == 0 {
			err = errLeaseLost
		}
		if err != nil {
			return false, err
		}
		return true, w.listStatus(ctx, tx, tenant, c, "skipped", reason, categorySkipped)
	}
	c.envelope, err = w.Bounces.Mint(ctx, tx, tenant, bounce.Target{Address: m.To[0], PersonID: c.person, EmailMessageID: c.logged})
	return false, err
}

// listShape says whether m may go out as c: a list message has exactly one
// address in To and none in Cc or Bcc (D80-22). Other kinds always may.
func listShape(c *claimed, m mail.Message) bool {
	return c.kind != "list" || len(m.To) == 1 && len(m.Cc)+len(m.Bcc) == 0
}

// listRecheck is why the person of a list row may no longer get mail, "" when
// they may. Opt-out and bounce are read with system access, as at preparation
// (D80-17). The sender's field access isn't known here, so a bounce is
// not-eligible, which never names a bounce that the sender can't see; so is an
// Email that is no longer to, the address the message was prepared for.
func listRecheck(ctx context.Context, tx pgx.Tx, tenant string, c *claimed, to string) (string, error) {
	var object string
	err := tx.QueryRow(ctx, "SELECT object FROM sc_flow.list_emails WHERE tenant_id=$1 AND id=$2", tenant, c.list).Scan(&object)
	table, known := personTables[object]
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "not-found", nil
	case err != nil:
		return "", err
	case !known:
		return "not-found", nil
	}
	converted := "false"
	if object == "Lead" {
		converted = "is_converted"
	}
	var optedOut, bounced, wasConverted bool
	var email string
	err = tx.QueryRow(ctx, "SELECT coalesce(has_opted_out_of_email,false),email_bounced_date IS NOT NULL,coalesce(email,''),"+converted+" FROM "+table+" WHERE tenant_id=$1 AND id=$2",
		tenant, c.person).Scan(&optedOut, &bounced, &email, &wasConverted)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "not-found", nil
	case err != nil:
		return "", err
	case wasConverted:
		return "not-eligible", nil
	case optedOut:
		return "opted-out", nil
	case bounced, !strings.EqualFold(strings.TrimSpace(email), strings.TrimSpace(to)):
		return "not-eligible", nil
	}
	return "", nil
}

// listResult records the outcome of a list row on its person, in the
// transaction tx that records it on the row: "" is sent, categoryUnknown is
// unknown, the access level's refusal fails with access-level, anything else
// fails with error. A queued person stays charged (D80-18).
func (w *Worker) listResult(ctx context.Context, tx pgx.Tx, tenant string, c *claimed, category string) error {
	switch category {
	case "":
		return w.listStatus(ctx, tx, tenant, c, "sent", "", "")
	case categoryUnknown:
		return w.listStatus(ctx, tx, tenant, c, "unknown", "", category)
	case gate.ErrBlocked.Error():
		return w.listStatus(ctx, tx, tenant, c, "failed", "access-level", category)
	}
	return w.listStatus(ctx, tx, tenant, c, "failed", "error", category)
}

// listStatus ends the queued person of c. Every end but sent is logged by list
// ID and category only: never an address, a token or a server's text.
func (w *Worker) listStatus(ctx context.Context, tx pgx.Tx, tenant string, c *claimed, status, reason, category string) error {
	_, err := tx.Exec(ctx, `UPDATE sc_flow.list_email_recipients SET status=$4,reason=nullif($5,''),updated_at=$6
 WHERE tenant_id=$1 AND list_email_id=$2 AND person_id=$3 AND status='queued'`, tenant, c.list, c.person, status, reason, w.now())
	if err == nil && status != "sent" {
		log.Printf("mail worker %s: list email %s for tenant %s: a person is %s: %s", w.Name, c.list, tenant, status, category)
	}
	return err
}
