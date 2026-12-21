package platform

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/mail/gate"
	"salescompel/internal/mail/outbox"
	"salescompel/internal/recordid"
)

// Reasons of a person that preparation ends (D80-19, D80-21): the sender is
// inactive or may no longer send email, the email access level refuses user
// mail, or the fifth preparation failed.
const (
	listSender      = "sender"
	listAccessLevel = "access-level"
	listError       = "error"
)

// listPrepareDelays is the wait after each of the first four failed
// preparations of a person (D80-19).
var listPrepareDelays = [outbox.MaxAttempts - 1]time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 40 * time.Minute}

// errListSender ends a preparation whose sender may no longer send email.
var errListSender = errors.New("list email: the sender may not send email")

// testHookListPrepared, when set, runs in a preparation after the
// EmailMessage is logged and before the outbox row is stored. An error fails
// the preparation.
var testHookListPrepared func(person string, now time.Time) error

// listTurn is the pending person that one preparation takes.
type listTurn struct {
	list, person, sender, object, template string

	day time.Time // the day the list was charged to
	due time.Time // when the person was due as this turn found them
}

// PrepareListEmail prepares one due pending person of the tenant's list
// emails, earliest first (D80-19). The person's row is locked and the work is
// one transaction as the list's sender: check again, merge, log, queue. An
// inactive sender or one without Send Email skips the rest of the list. A
// failed preparation rolls back, and a transaction of its own counts the
// attempt; when that fails too, nothing is counted and the error is returned.
// A panic while preparing is a failed preparation, so it can't stop the
// worker on the same person again and again.
func (s *Store) PrepareListEmail(ctx context.Context, tenant string, now time.Time) (bool, error) {
	turn, found, err := s.nextListTurn(ctx, tenant, now)
	if err != nil || !found {
		return false, err
	}
	err = s.prepareListGuarded(ctx, tenant, turn, now)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, errListSender) || errors.Is(err, errInactiveUser):
		return true, s.skipListSender(ctx, tenant, turn, now)
	case ctx.Err() != nil:
		return false, err // Shutdown: the person isn't at fault.
	}
	return true, s.countListFailure(ctx, tenant, turn, now, err)
}

// prepareListGuarded runs the sender's transaction of t and turns a panic in
// it, which rolls the transaction back, into an error. Only the panic's type
// is logged: its value could hold record data.
func (s *Store) prepareListGuarded(ctx context.Context, tenant string, t listTurn, now time.Time) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("list email %s for tenant %s: panic of type %T while preparing a person", t.list, tenant, r)
			err = fmt.Errorf("list email preparation panicked: %T", r)
		}
	}()
	return s.within(ctx, Principal{Tenant: tenant, User: t.sender}, func(s *Store, p Principal) error {
		return s.prepareListTurn(ctx, p, t, now)
	})
}

// nextListTurn finds the earliest due pending person in a short transaction
// of the tenant that skips the people other workers are preparing.
func (s *Store) nextListTurn(ctx context.Context, tenant string, now time.Time) (listTurn, bool, error) {
	tx, err := emailTx(ctx, s, tenant)
	if err != nil {
		return listTurn{}, false, err
	}
	defer tx.Rollback(ctx)
	var t listTurn
	err = tx.QueryRow(ctx, `SELECT r.list_email_id,r.person_id,l.created_by,l.object,l.template_id,l.charged_day,r.due_at
		FROM sc_flow.list_email_recipients r JOIN sc_flow.list_emails l ON l.tenant_id=r.tenant_id AND l.id=r.list_email_id
		WHERE r.tenant_id=$1 AND r.status='pending' AND r.due_at<=$2 ORDER BY r.due_at,r.list_email_id,r.person_id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`,
		tenant, now).Scan(&t.list, &t.person, &t.sender, &t.object, &t.template, &t.day, &t.due)
	if errors.Is(err, pgx.ErrNoRows) {
		return listTurn{}, false, nil
	}
	return t, err == nil, err
}

// prepareListTurn prepares t as the sender p in p's transaction. A person
// another worker took meanwhile is left alone.
func (s *Store) prepareListTurn(ctx context.Context, p Principal, t listTurn, now time.Time) error {
	var locked bool
	err := s.tx.QueryRow(ctx, `SELECT true FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND list_email_id=$2 AND person_id=$3
		AND status='pending' AND due_at<=$4 FOR UPDATE SKIP LOCKED`, p.Tenant, t.list, t.person, now).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !p.Perms.System().EmailSingle {
		return errListSender
	}
	if err := gate.Check(ctx, s.tx, p.Tenant, gate.User); errors.Is(err, gate.ErrBlocked) {
		return listEnd(ctx, s.tx, p.Tenant, t, "failed", listAccessLevel, now)
	} else if err != nil {
		return err
	}
	people, err := listEligibility(ctx, s, p, t.object, []string{t.person})
	if err != nil {
		return err
	}
	if reason := people[0].Reason; reason != nil {
		return listEnd(ctx, s.tx, p.Tenant, t, "skipped", *reason, now)
	}
	addresses, err := listReadable(ctx, s, p, t.object, []string{t.person})
	if err != nil {
		return err
	}
	// One address in To, no Cc or Bcc, merged as the sender (D80-22).
	in := emailInput{To: []string{addresses[t.person]}, TemplateID: t.template, RecipientID: t.person, Log: true}
	msg, err := s.emailMessage(ctx, p, in)
	if err != nil {
		return err
	}
	logged, err := s.logEmail(ctx, p, in, msg, nil, now)
	if err != nil {
		return err
	}
	if testHookListPrepared != nil {
		if err := testHookListPrepared(t.person, now); err != nil {
			return err
		}
	}
	id, err := recordid.New("0EO")
	if err != nil {
		return err
	}
	if _, err = s.tx.Exec(ctx, `INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,message,recipients,run_as,person_id,email_message_id,list_email_id,due_at,created_at,updated_at)
		VALUES($1,$2,'list',$3,1,$4,$5,$6,$7,$8,$8,$8)`, p.Tenant, id, msg, p.User, t.person, logged, t.list, now); err != nil {
		return err
	}
	_, err = s.tx.Exec(ctx, `UPDATE sc_flow.list_email_recipients SET status='queued',email_message_id=$4,updated_at=$5
		WHERE tenant_id=$1 AND list_email_id=$2 AND person_id=$3`, p.Tenant, t.list, t.person, logged, now)
	return err
}

// listEnd ends a person before queuing with status and reason and refunds
// their charge to the list's day (D80-18). The refund is the last write.
func listEnd(ctx context.Context, tx pgx.Tx, tenant string, t listTurn, status, reason string, now time.Time) error {
	tag, err := tx.Exec(ctx, `UPDATE sc_flow.list_email_recipients SET status=$4,reason=$5,updated_at=$6
		WHERE tenant_id=$1 AND list_email_id=$2 AND person_id=$3 AND status='pending'`, tenant, t.list, t.person, status, reason, now)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	log.Printf("list email %s for tenant %s: a person is %s: %s", t.list, tenant, status, reason)
	return refundMassEmails(ctx, tx, tenant, 1, t.day)
}

// skipListSender skips every pending person of t's list with the reason
// sender and refunds them, in a transaction of the tenant (D80-21).
func (s *Store) skipListSender(ctx context.Context, tenant string, t listTurn, now time.Time) error {
	tx, err := emailTx(ctx, s, tenant)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var n int
	err = tx.QueryRow(ctx, `WITH skipped AS (UPDATE sc_flow.list_email_recipients SET status='skipped',reason=$3,updated_at=$4
		WHERE tenant_id=$1 AND list_email_id=$2 AND status='pending' RETURNING 1) SELECT count(*)::int FROM skipped`, tenant, t.list, listSender, now).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		if err = refundMassEmails(ctx, tx, tenant, n, t.day); err != nil {
			return err
		}
		log.Printf("list email %s for tenant %s: %d people are skipped: %s", t.list, tenant, n, listSender)
	}
	return tx.Commit(ctx)
}

// countListFailure counts a failed preparation of t in a transaction of its
// own: the person is due again after the next delay, and the fifth failure
// fails them with the reason error and refunds them. The log names the kind of
// failure only. A failure is counted once: a person whose due time moved past
// the one t found was counted already, by this turn or by another worker's.
func (s *Store) countListFailure(ctx context.Context, tenant string, t listTurn, now time.Time, cause error) error {
	tx, err := emailTx(ctx, s, tenant)
	if err != nil {
		return fmt.Errorf("count a failed list email preparation: %w", err)
	}
	defer tx.Rollback(ctx)
	var attempts int
	err = tx.QueryRow(ctx, `SELECT attempts FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND list_email_id=$2 AND person_id=$3
		AND status='pending' AND due_at<=$4 FOR UPDATE`, tenant, t.list, t.person, t.due).Scan(&attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // Prepared or counted meanwhile.
	}
	if err != nil {
		return fmt.Errorf("count a failed list email preparation: %w", err)
	}
	attempts++
	log.Printf("list email %s for tenant %s: preparing a person failed (%s), attempt %d", t.list, tenant, listFailureKind(cause), attempts)
	if attempts >= outbox.MaxAttempts {
		_, err = tx.Exec(ctx, `UPDATE sc_flow.list_email_recipients SET attempts=$4,status='failed',reason=$5,updated_at=$6
			WHERE tenant_id=$1 AND list_email_id=$2 AND person_id=$3`, tenant, t.list, t.person, attempts, listError, now)
		if err == nil {
			err = refundMassEmails(ctx, tx, tenant, 1, t.day)
		}
	} else {
		_, err = tx.Exec(ctx, `UPDATE sc_flow.list_email_recipients SET attempts=$4,due_at=$5,updated_at=$6
			WHERE tenant_id=$1 AND list_email_id=$2 AND person_id=$3`, tenant, t.list, t.person, attempts, now.Add(listPrepareDelays[attempts-1]), now)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return fmt.Errorf("count a failed list email preparation: %w", err)
	}
	return nil
}

// listFailureKind names a failure without its text, which could hold record
// data: a database error by its SQLSTATE, an API error by its code.
func listFailureKind(err error) string {
	var pg *pgconn.PgError
	var action *actionError
	var api *APIError
	switch {
	case errors.As(err, &pg):
		return "database error " + pg.Code
	case errors.As(err, &action):
		return action.StatusCode
	case errors.As(err, &api):
		return api.Code
	}
	return "error"
}
