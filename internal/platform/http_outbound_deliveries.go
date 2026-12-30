package platform

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/records"
)

// Setup endpoints of the queued and failed deliveries of outbound messages
// (Plan 98): candidate/outboundDeliveries.

// outboundDeliveryPage is how many deliveries one page holds. A test lowers it.
var outboundDeliveryPage = 100

// outboundDeliveryItem is one delivery. The columns come in this order. The
// lease isn't shown.
type outboundDeliveryItem struct {
	ID         string    `json:"id"`
	MessageID  string    `json:"messageId"`
	Object     string    `json:"object"`
	Message    string    `json:"message"`
	RecordID   string    `json:"recordId"`
	State      string    `json:"state"`
	Attempts   int       `json:"attempts"`
	DueAt      time.Time `json:"dueAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	LastError  string    `json:"lastError"`
	LastStatus int       `json:"lastStatus"`
}

// outboundDeliveryList is one page. Next is the cursor of the next page, or ""
// on the last one.
type outboundDeliveryList struct {
	Items []outboundDeliveryItem `json:"items"`
	Next  string                 `json:"next"`
}

func outboundDeliveryNotFound() error {
	return problem(404, "NOT_FOUND", "Delivery not found")
}

const outboundDeliverySelect = `SELECT d.id,d.message_id,m.sobject_type,m.name,d.record_id,d.state,d.attempts,d.due_at,d.expires_at,
 d.created_at,d.updated_at,coalesce(d.last_error,''),coalesce(d.last_status,0)
 FROM sc_flow.outbound_deliveries d JOIN sc_flow.outbound_messages m ON m.tenant_id=$1 AND m.id=d.message_id WHERE d.tenant_id=$1 AND `

func outboundDeliveryRows(ctx context.Context, tx pgx.Tx, which string, args ...any) ([]outboundDeliveryItem, error) {
	rows, err := tx.Query(ctx, outboundDeliverySelect+which, args...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[outboundDeliveryItem])
	for i := range items {
		d := &items[i]
		d.DueAt, d.ExpiresAt, d.CreatedAt, d.UpdatedAt = d.DueAt.UTC(), d.ExpiresAt.UTC(), d.CreatedAt.UTC(), d.UpdatedAt.UTC()
	}
	return items, err
}

// outboundDeliveryCursor names the last row of a page by what the list is
// sorted by, and not by the row alone: a waiting delivery is often sent, and its
// row deleted, before the next page is read.
func outboundDeliveryCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixMicro(), 10) + "_" + id))
}

var outboundDeliveryID = regexp.MustCompile(`^04l[0-9A-Za-z]{15}$`)

// outboundDeliveryLatest is the end of the year 9999 in microseconds. The
// database can't hold every time that a made-up cursor could name.
const outboundDeliveryLatest = 253402300799999999

// parseOutboundDeliveryCursor accepts only what outboundDeliveryCursor writes.
func parseOutboundDeliveryCursor(cursor string) (at time.Time, id string, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return at, "", false
	}
	micros, id, _ := strings.Cut(string(raw), "_")
	n, err := strconv.ParseInt(micros, 10, 64)
	if err != nil || n < 0 || n > outboundDeliveryLatest || !outboundDeliveryID.MatchString(id) {
		return at, "", false
	}
	at = time.UnixMicro(n)
	return at, id, outboundDeliveryCursor(at, id) == cursor
}

// listOutboundDeliveries is one page after the cursor before: the failed
// deliveries, the latest failure first, or the waiting ones, the oldest first.
func listOutboundDeliveries(ctx context.Context, tx pgx.Tx, tenant string, failed bool, before string) (outboundDeliveryList, error) {
	page := outboundDeliveryList{Items: []outboundDeliveryItem{}}
	var after *time.Time
	var afterID string
	if before != "" {
		at, id, ok := parseOutboundDeliveryCursor(before)
		if !ok {
			return page, invalid("INVALID_INPUT", "before must be the next value of a page")
		}
		after, afterID = &at, id
	}
	which := `d.state<>'failed' AND ($2::timestamptz IS NULL OR (d.created_at,d.id)>($2,$3::text)) ORDER BY d.created_at,d.id LIMIT $4`
	if failed {
		which = `d.state='failed' AND ($2::timestamptz IS NULL OR (d.updated_at,d.id)<($2,$3::text)) ORDER BY d.updated_at DESC,d.id DESC LIMIT $4`
	}
	items, err := outboundDeliveryRows(ctx, tx, which, tenant, after, afterID, outboundDeliveryPage+1)
	if err != nil {
		return page, err
	}
	if len(items) > outboundDeliveryPage {
		items = items[:outboundDeliveryPage]
		last := items[len(items)-1]
		at := last.CreatedAt
		if failed {
			at = last.UpdatedAt
		}
		page.Next = outboundDeliveryCursor(at, last.ID)
	}
	page.Items = append(page.Items, items...)
	return page, nil
}

// lockOutboundDelivery locks a delivery for a change and refuses one that is
// being sent (D98-10). It takes the message first, as the worker and a deploy
// that deletes the message do: the other order could deadlock. The row can be
// gone once the locks are there, because it was sent or its message was deleted.
func lockOutboundDelivery(ctx context.Context, tx pgx.Tx, tenant, id string) error {
	missing := func(err error) error {
		if errors.Is(err, pgx.ErrNoRows) {
			return outboundDeliveryNotFound()
		}
		return err
	}
	var message, state string
	if err := tx.QueryRow(ctx, "SELECT message_id FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND id=$2", tenant, id).Scan(&message); err != nil {
		return missing(err)
	}
	if _, err := tx.Exec(ctx, "SELECT FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE", tenant, message); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, "SELECT state FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND id=$2 FOR UPDATE", tenant, id).Scan(&state); err != nil {
		return missing(err)
	}
	if state == "sending" {
		return problem(409, "CONFLICT", "The delivery is being sent. Try again when that has ended.")
	}
	return nil
}

// retryOutboundDelivery makes a delivery due now and gives a failed one another
// lifetime. The attempts and the last error stay (D98-10). The delivery of a
// message that is off waits until the message is turned on.
func retryOutboundDelivery(ctx context.Context, tx pgx.Tx, tenant, id string) (outboundDeliveryItem, error) {
	if err := lockOutboundDelivery(ctx, tx, tenant, id); err != nil {
		return outboundDeliveryItem{}, err
	}
	now := time.Now() // After the wait for the locks.
	if _, err := tx.Exec(ctx, `UPDATE sc_flow.outbound_deliveries SET state='pending',due_at=$3::timestamptz,updated_at=$3::timestamptz,
 expires_at=CASE WHEN state='failed' THEN $4::timestamptz ELSE expires_at END WHERE tenant_id=$1 AND id=$2`,
		tenant, id, now, now.Add(records.OutboundLifetime)); err != nil {
		return outboundDeliveryItem{}, err
	}
	items, err := outboundDeliveryRows(ctx, tx, "d.id=$2", tenant, id)
	if err != nil {
		return outboundDeliveryItem{}, err
	}
	if len(items) == 0 {
		return outboundDeliveryItem{}, outboundDeliveryNotFound()
	}
	return items[0], nil
}

func deleteOutboundDelivery(ctx context.Context, tx pgx.Tx, tenant, id string) error {
	if err := lockOutboundDelivery(ctx, tx, tenant, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND id=$2", tenant, id)
	return err
}

// serveOutboundDeliveries is candidate/outboundDeliveries. Every route needs
// Modify All Data (S8, D98-19).
func serveOutboundDeliveries(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string) {
	if !flowLogAccess(p, w, rest, 2) {
		return
	}
	ctx := r.Context()
	var out any
	var err error
	switch {
	case len(rest) == 0:
		if !method(w, r, "GET") {
			return
		}
		q := r.URL.Query()
		state := q.Get("state")
		if state != "" && state != "waiting" && state != "failed" {
			err = invalid("INVALID_INPUT", "state must be waiting or failed")
			break
		}
		err = readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) (e error) {
			out, e = listOutboundDeliveries(ctx, tx, p.Tenant, state == "failed", q.Get("before"))
			return e
		})
	case len(rest) == 1:
		if !method(w, r, "DELETE") {
			return
		}
		err = s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) error {
			return deleteOutboundDelivery(ctx, sc.tx, p.Tenant, rest[0])
		})
		if err == nil {
			w.WriteHeader(204)
			return
		}
	case rest[1] == "retry":
		if !method(w, r, "POST") {
			return
		}
		err = s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) (e error) {
			out, e = retryOutboundDelivery(ctx, sc.tx, p.Tenant, rest[0])
			return e
		})
	default:
		err = routeNotFound()
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, out)
}
