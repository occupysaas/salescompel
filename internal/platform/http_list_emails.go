package platform

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// serveListEmails is candidate/listEmails[/<id>] (Plan 80, D80-16): POST
// creates a list email, GET lists the newest 50 the caller may see, and GET
// with an ID shows one with a status per person.
func serveListEmails(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string, o Options) {
	ctx := r.Context()
	switch len(rest) {
	case 0:
		if !method(w, r, "GET", "POST") {
			return
		}
		if r.Method == "POST" {
			var in listEmailInput
			bodyErr := readRuleBody(r, &in)
			out, err := s.CreateListEmail(ctx, p, o.mailer(), in, bodyErr, o.now())
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, out)
			return
		}
		var out []listEmailView
		err := readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) (e error) {
			out, e = readListEmails(ctx, tx, p.Tenant, p.User, listEmailVisible(p))
			return e
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	case 1:
		if !method(w, r, "GET") {
			return
		}
		// A 15-character ID names the same list; a malformed one names none.
		id, err := recordid.Normalize(listEmailPrefix, rest[0])
		if err != nil {
			writeError(w, errListEmailNotFound)
			return
		}
		var out listEmailDetail
		err = readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) (e error) {
			out, e = readListEmail(ctx, tx, p.Tenant, p.User, listEmailVisible(p), id)
			return e
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	default:
		writeError(w, errListEmailNotFound)
	}
}

// listEmailColumns reads a list and its counts; listEmailFrom joins the
// recipients. They take the tenant as $1, whether the caller sees every
// list of the tenant as $2 (D80-21), and the caller's user ID as $3: without
// $2 only that user's own lists match.
const listEmailColumns = `SELECT l.id,l.request_id,l.object,l.template_id,l.created_by,l.created_at,count(r.person_id)::int,
	count(*) FILTER (WHERE r.status='pending')::int,count(*) FILTER (WHERE r.status='queued')::int,
	count(*) FILTER (WHERE r.status='sent')::int,count(*) FILTER (WHERE r.status='failed')::int,
	count(*) FILTER (WHERE r.status='skipped')::int,count(*) FILTER (WHERE r.status='unknown')::int`

const listEmailFrom = ` FROM sc_flow.list_emails l LEFT JOIN sc_flow.list_email_recipients r ON r.tenant_id=l.tenant_id AND r.list_email_id=l.id
	WHERE l.tenant_id=$1 AND ($2::boolean OR l.created_by=$3::text)`

// scanListEmail reads one row of listEmailColumns.
func scanListEmail(row pgx.Row) (listEmailView, error) {
	var v listEmailView
	var created time.Time
	err := row.Scan(&v.ID, &v.RequestID, &v.Object, &v.TemplateID, &v.CreatedByID, &created, &v.Total,
		&v.Pending, &v.Queued, &v.Sent, &v.Failed, &v.Skipped, &v.Unknown)
	v.CreatedDate = created.UTC().Format(restTimeLayout)
	// Running until nobody is pending or queued (D80-20).
	v.Status = "Sent"
	if v.Pending+v.Queued > 0 {
		v.Status = "Running"
	}
	return v, err
}

// readListEmails is the newest lists of user, or of every creator when all
// is set, at most listEmailOverview, without their recipients.
func readListEmails(ctx context.Context, tx pgx.Tx, tenant, user string, all bool) ([]listEmailView, error) {
	rows, err := tx.Query(ctx, listEmailColumns+listEmailFrom+" GROUP BY l.tenant_id,l.id ORDER BY l.created_at DESC,l.id DESC LIMIT $4",
		tenant, all, user, listEmailOverview)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []listEmailView{}
	for rows.Next() {
		v, err := scanListEmail(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// readListEmail is list id of user, or of any creator when all is set, with
// a status and reason per person, ordered by ID. A list of another creator,
// of another tenant or none at all is errListEmailNotFound, all alike.
func readListEmail(ctx context.Context, tx pgx.Tx, tenant, user string, all bool, id string) (listEmailDetail, error) {
	view, err := scanListEmail(tx.QueryRow(ctx, listEmailColumns+listEmailFrom+" AND l.id=$4 GROUP BY l.tenant_id,l.id", tenant, all, user, id))
	v := listEmailDetail{listEmailView: view}
	if errors.Is(err, pgx.ErrNoRows) {
		return v, errListEmailNotFound
	}
	if err != nil {
		return v, err
	}
	rows, err := tx.Query(ctx, "SELECT person_id,status,reason FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND list_email_id=$2 ORDER BY person_id", tenant, v.ID)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	v.Recipients = []listRecipient{}
	for rows.Next() {
		var r listRecipient
		if err := rows.Scan(&r.ID, &r.Status, &r.Reason); err != nil {
			return v, err
		}
		v.Recipients = append(v.Recipients, r)
	}
	return v, rows.Err()
}
