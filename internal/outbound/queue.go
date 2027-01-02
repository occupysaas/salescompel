package outbound

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The values of last_error (D98-11). Nothing else about a failure is stored or
// logged, because an answer, a URL and a field value can hold secrets.
const (
	ErrorAddress     = "address"     // The endpoint's address isn't allowed.
	ErrorTimeout     = "timeout"     // No whole answer in time.
	ErrorTransport   = "transport"   // The connection failed.
	ErrorSize        = "size"        // The message or the answer is too large.
	ErrorStatus      = "status"      // Another status than 200.
	ErrorAck         = "ack"         // No acknowledgment in the answer.
	ErrorUser        = "user"        // The "User to send as" is missing or inactive.
	ErrorMessage     = "message"     // The message or a value can't be sent.
	ErrorInterrupted = "interrupted" // The outcome is unknown.
)

const (
	failedKeep  = 7 * 24 * time.Hour // How long Setup lists a failed delivery (D98-10).
	backoffStep = 8                  // From this attempt on Backoff stays at MaxBackoff.
	messageRest = time.Minute        // How long a message waits after a call without an answer (D98-07).
)

// delivery is one claimed row.
type delivery struct{ id, record string }

// batch is what one call sends: deliveries of one message, oldest first, which
// this worker leased. All have had the same number of attempts.
type batch struct {
	message, object, name string
	attempts              int
	deliveries            []delivery
	leaseEnd              time.Time
}

func ids(ds []delivery) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.id
	}
	return out
}

// expire settles the rows that nothing sends anymore. A lease that ran out
// counts as an attempt, because its outcome is unknown. A row past its lifetime
// fails without another one, also when its message is off. Rows that somebody
// else holds wait for the next round, so this waits for nothing and can't
// deadlock with a deploy that deletes a message.
func expire(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error {
	waits := make([]float64, backoffStep)
	for i := range waits {
		waits[i] = Backoff(i + 1).Seconds()
	}
	_, err := tx.Exec(ctx, `UPDATE sc_flow.outbound_deliveries SET state='pending',attempts=attempts+1,last_error=$3,last_status=NULL,
 due_at=$2::timestamptz+make_interval(secs=>($4::float8[])[least(attempts+1,$5)]),lease_owner=NULL,lease_until=NULL,updated_at=$2
 WHERE tenant_id=$1 AND id IN (SELECT id FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND state='sending' AND lease_until<=$2 FOR UPDATE SKIP LOCKED)`,
		tenant, now, ErrorInterrupted, waits, backoffStep)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE sc_flow.outbound_deliveries SET state='failed',updated_at=$2
 WHERE tenant_id=$1 AND id IN (SELECT id FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND state='pending' AND expires_at<=$2 FOR UPDATE SKIP LOCKED)`, tenant, now)
	return err
}

// prune deletes the failed rows that Setup has listed long enough.
func prune(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error {
	_, err := tx.Exec(ctx, `DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND id IN
 (SELECT id FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND state='failed' AND updated_at<$2 FOR UPDATE SKIP LOCKED)`, tenant, now.Add(-failedKeep))
	return err
}

// claim leases a batch of the message with the oldest due delivery, or returns
// nil.
func claim(ctx context.Context, tx pgx.Tx, tenant, token string, now time.Time, lease time.Duration) (*batch, error) {
	b, err := lockMessage(ctx, tx, tenant, now)
	if err != nil || b == nil {
		return nil, err
	}
	b.leaseEnd = now.Add(lease)
	if err = leaseRows(ctx, tx, tenant, token, b, now); err != nil || len(b.deliveries) == 0 {
		return nil, err
	}
	return b, nil
}

// lockMessage picks the message and locks it, so that one call per message is
// under way (D98-07). The lock lets saves queue meanwhile. A message whose
// endpoint didn't answer rests, and then queues behind what came due during the
// rest, so that its backlog can't keep the workers from the other messages.
func lockMessage(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) (*batch, error) {
	var b batch
	err := tx.QueryRow(ctx, `SELECT m.id,m.sobject_type,m.name FROM sc_flow.outbound_messages m
 JOIN LATERAL (SELECT d.due_at FROM sc_flow.outbound_deliveries d WHERE d.tenant_id=m.tenant_id AND d.message_id=m.id
  AND d.state='pending' AND d.due_at<=$2 AND d.expires_at>$2 ORDER BY d.due_at,d.id LIMIT 1) o ON true
 WHERE m.tenant_id=$1 AND m.sending AND (m.rest_until IS NULL OR m.rest_until<=$2) AND NOT EXISTS(SELECT FROM sc_flow.outbound_deliveries s WHERE s.tenant_id=m.tenant_id AND s.message_id=m.id AND s.state='sending')
 ORDER BY greatest(o.due_at,m.rest_until),m.id LIMIT 1 FOR NO KEY UPDATE OF m SKIP LOCKED`, tenant, now).Scan(&b.message, &b.object, &b.name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &b, err
}

// leaseRows leases the message's oldest due rows and adds them to b. It has a
// snapshot of its own, taken after the lock, and so sees what another claim
// committed before this one got the lock. Then it leases none.
func leaseRows(ctx context.Context, tx pgx.Tx, tenant, token string, b *batch, now time.Time) error {
	rows, err := tx.Query(ctx, `WITH due AS (SELECT id,attempts,due_at FROM sc_flow.outbound_deliveries d
  WHERE d.tenant_id=$1 AND d.message_id=$2 AND d.state='pending' AND d.due_at<=$3 AND d.expires_at>$3
  AND d.attempts=(SELECT o.attempts FROM sc_flow.outbound_deliveries o WHERE o.tenant_id=$1 AND o.message_id=$2 AND o.state='pending'
   AND o.due_at<=$3 AND o.expires_at>$3 ORDER BY o.due_at,o.id LIMIT 1)
  AND NOT EXISTS(SELECT FROM sc_flow.outbound_deliveries s WHERE s.tenant_id=$1 AND s.message_id=$2 AND s.state='sending')
  ORDER BY d.due_at,d.id LIMIT $4 FOR UPDATE OF d SKIP LOCKED)
 UPDATE sc_flow.outbound_deliveries SET state='sending',lease_owner=$5,lease_until=$6,updated_at=$3
 WHERE tenant_id=$1 AND id IN (SELECT id FROM due) RETURNING id,record_id,attempts,due_at`,
		tenant, b.message, now, MaxNotifications, token, b.leaseEnd)
	if err != nil {
		return err
	}
	type leased struct {
		delivery
		due time.Time
	}
	var all []leased
	var l leased
	if _, err = pgx.ForEachRow(rows, []any{&l.id, &l.record, &b.attempts, &l.due}, func() error {
		all = append(all, l)
		return nil
	}); err != nil {
		return err
	}
	slices.SortFunc(all, func(x, y leased) int { return cmp.Or(x.due.Compare(y.due), cmp.Compare(x.id, y.id)) })
	for _, l := range all {
		b.deliveries = append(b.deliveries, l.delivery)
	}
	return nil
}

// holdMessage keeps a deploy from deleting the message until tx ends. Every
// change of leased rows takes it first: the delete takes the message and then
// its deliveries, and the other order could deadlock.
func holdMessage(ctx context.Context, tx pgx.Tx, tenant, message string) error {
	_, err := tx.Exec(ctx, "SELECT FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE", tenant, message)
	return err
}

// renew extends the lease right before the send and returns its new end. It
// returns the zero time, and changes nothing, unless all rows are still leased
// by token, the message is still on, the catalog is still the one of revision,
// by which the message was built, and the tenant isn't a rehearsal: then nothing
// may be sent. A deploy or a switch that commits after this comes too late for
// this send, which can still wait for a callout slot.
func renew(ctx context.Context, tx pgx.Tx, tenant, token, message string, revision int64, rows []string, clock func() time.Time, lease time.Duration) (time.Time, error) {
	if err := holdMessage(ctx, tx, tenant, message); err != nil {
		return time.Time{}, err
	}
	now := clock() // After the wait for a deploy that holds the message.
	until := now.Add(lease)
	var ours int
	err := tx.QueryRow(ctx, `WITH held AS (SELECT id FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND id=ANY($2) AND state='sending' AND lease_owner=$3 AND lease_until>$4 FOR UPDATE),
 renewed AS (UPDATE sc_flow.outbound_deliveries SET lease_until=$5 WHERE tenant_id=$1 AND id IN (SELECT id FROM held)
  AND (SELECT count(*) FROM held)=cardinality($2::text[])
  AND EXISTS(SELECT FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND id=$6 AND sending)
  AND EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=$1 AND revision=$7)
  AND EXISTS(SELECT FROM public.tenants WHERE id=$1 AND NOT rehearsal) RETURNING id)
 SELECT count(*) FROM renewed`, tenant, rows, token, now, until, message, revision).Scan(&ours)
	if err != nil || ours != len(rows) {
		return time.Time{}, err
	}
	return until, nil
}

// outcome is what became of leased rows. The zero value puts them back at once,
// without an attempt.
type outcome struct {
	delivered bool
	failure   string // One of the errors above.
	status    int    // The answer's HTTP status, or 0.
	wait      time.Duration
}

// rest lets the message wait after a call that got no answer, and ends that
// after an acknowledgment. It takes the message's lock, so it comes before any
// change of the deliveries, as in holdMessage.
func rest(ctx context.Context, tx pgx.Tx, tenant, message string, o outcome, now time.Time) error {
	var err error
	switch {
	case o.delivered:
		_, err = tx.Exec(ctx, "UPDATE sc_flow.outbound_messages SET rest_until=NULL WHERE tenant_id=$1 AND id=$2 AND rest_until IS NOT NULL", tenant, message)
	case o.failure == ErrorTimeout || o.failure == ErrorTransport || o.failure == ErrorAddress:
		_, err = tx.Exec(ctx, "UPDATE sc_flow.outbound_messages SET rest_until=$3 WHERE tenant_id=$1 AND id=$2", tenant, message, now.Add(messageRest))
	}
	return err
}

// record stores the outcome of the rows that token still leases.
func record(ctx context.Context, tx pgx.Tx, tenant, token string, b *batch, rows []string, o outcome, now time.Time) error {
	if err := rest(ctx, tx, tenant, b.message, o, now); err != nil {
		return err
	}
	if err := holdMessage(ctx, tx, tenant, b.message); err != nil {
		return err
	}
	const ours = " WHERE tenant_id=$1 AND id=ANY($2) AND state='sending' AND lease_owner=$3"
	if o.status < 100 || o.status > 999 {
		o.status = 0 // The column refuses what an endpoint can still answer, such as 099.
	}
	var err error
	switch {
	case o.delivered:
		_, err = tx.Exec(ctx, "DELETE FROM sc_flow.outbound_deliveries"+ours, tenant, rows, token)
	case o.failure != "":
		_, err = tx.Exec(ctx, `UPDATE sc_flow.outbound_deliveries SET state='pending',attempts=$4,last_error=$5,last_status=nullif($6,0),
 due_at=$7,lease_owner=NULL,lease_until=NULL,updated_at=$8`+ours, tenant, rows, token, b.attempts+1, o.failure, o.status, now.Add(Backoff(b.attempts+1)), now)
	default:
		_, err = tx.Exec(ctx, `UPDATE sc_flow.outbound_deliveries SET state='pending',due_at=CASE WHEN $4::float8=0 THEN due_at ELSE $5::timestamptz+make_interval(secs=>$4) END,lease_owner=NULL,lease_until=NULL,updated_at=$5`+ours,
			tenant, rows, token, o.wait.Seconds(), now)
	}
	return err
}
