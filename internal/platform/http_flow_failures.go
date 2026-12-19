package platform

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	flowFailuresPage       = 100
	flowErrorRecipientsMax = 20
)

var errNoLogEntry = problem(404, "NOT_FOUND", "Log entry not found")

// flowFailureView is one entry of the flow run log. Values that an entry
// doesn't have are "".
type flowFailureView struct {
	ID            string    `json:"id"`
	Flow          string    `json:"flow"`
	Version       int       `json:"version"`
	Element       string    `json:"element"`
	ElementKind   string    `json:"elementKind"`
	Code          string    `json:"code"`
	Message       string    `json:"message"`
	Source        string    `json:"source"`
	RecordID      string    `json:"recordId"`
	RunAs         string    `json:"runAs"`
	RunAsName     string    `json:"runAsName"`
	InterviewGUID string    `json:"interviewGuid"`
	EmailStatus   string    `json:"emailStatus"`
	FailedAt      time.Time `json:"failedAt"`
}

type flowFailurePage struct {
	Items []flowFailureView `json:"items"`
	More  bool              `json:"more"`
}

// flowErrorEmail is who gets the error emails; an empty list means the user
// who last modified the flow.
type flowErrorEmail struct {
	Recipients []string `json:"recipients"`
}

// flowLogAccess answers the request when the caller lacks Modify All Data or
// the path is longer than the route allows.
func flowLogAccess(p Principal, w http.ResponseWriter, rest []string, longest int) bool {
	if !p.Perms.System().ModifyAllData {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", "Modify All Data is required"))
		return false
	}
	if len(rest) > longest {
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
		return false
	}
	return true
}

// serveFlowFailures is candidate/flowFailures[/<id>]: the failed interviews
// in the flow run log.
func serveFlowFailures(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string) {
	if !flowLogAccess(p, w, rest, 1) {
		return
	}
	ctx := r.Context()
	if len(rest) == 1 {
		if !method(w, r, "GET", "DELETE") {
			return
		}
		if r.Method == "GET" {
			var entry flowFailureView
			err := readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) (e error) {
				entry, e = getFlowFailure(ctx, tx, p.Tenant, rest[0])
				return e
			})
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, 200, entry)
			return
		}
		err := s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) error {
			return deleteFlowFailure(ctx, sc.tx, p.Tenant, rest[0])
		})
		if err != nil {
			writeError(w, err)
			return
		}
		w.WriteHeader(204)
		return
	}
	if !method(w, r, "GET") {
		return
	}
	var page flowFailurePage
	q := r.URL.Query()
	err := readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) (e error) {
		page, e = listFlowFailures(ctx, tx, p.Tenant, q.Get("flow"), q.Get("before"))
		return e
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, page)
}

// storableText reports whether PostgreSQL can hold s, so whether any row can match it.
func storableText(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

// selectFlowFailures reads log entries as scanFlowFailure takes them.
const selectFlowFailures = `SELECT f.id,f.flow_name,f.version_number,f.element,f.element_kind,f.code,f.message,f.source,coalesce(f.record_id,''),
 f.run_as,coalesce(u.name,''),f.interview_guid,coalesce(f.email_status,''),f.failed_at
 FROM sc_flow.interview_failures f LEFT JOIN sc_setup.users u ON (u.tenant_id,u.id)=(f.tenant_id,f.run_as)
 WHERE f.tenant_id=$1 AND `

func scanFlowFailure(row pgx.Row) (flowFailureView, error) {
	var v flowFailureView
	err := row.Scan(&v.ID, &v.Flow, &v.Version, &v.Element, &v.ElementKind, &v.Code, &v.Message, &v.Source, &v.RecordID,
		&v.RunAs, &v.RunAsName, &v.InterviewGUID, &v.EmailStatus, &v.FailedAt)
	v.FailedAt = v.FailedAt.UTC()
	return v, err
}

func getFlowFailure(ctx context.Context, tx pgx.Tx, tenant, id string) (flowFailureView, error) {
	v, err := scanFlowFailure(tx.QueryRow(ctx, selectFlowFailures+"f.id=$2", tenant, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return v, errNoLogEntry
	}
	return v, err
}

// listFlowFailures is one page of the log, newest first, after the entry
// before. The flow filter matches the name an entry was logged with, which a
// renamed flow keeps.
func listFlowFailures(ctx context.Context, tx pgx.Tx, tenant, flowName, before string) (flowFailurePage, error) {
	page := flowFailurePage{Items: []flowFailureView{}}
	var after *time.Time
	if before != "" {
		err := pgx.ErrNoRows
		if storableText(before) {
			err = tx.QueryRow(ctx, "SELECT failed_at FROM sc_flow.interview_failures WHERE tenant_id=$1 AND id=$2", tenant, before).Scan(&after)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return page, problem(400, "INVALID_INPUT", "before must be the id of a log entry")
		}
		if err != nil {
			return page, err
		}
	}
	if !storableText(flowName) {
		return page, nil
	}
	rows, err := tx.Query(ctx, selectFlowFailures+`($2::text='' OR lower(f.flow_name)=lower($2))
 AND ($3::timestamptz IS NULL OR f.failed_at<=$3 AND (f.failed_at<$3 OR f.id>$4))
 ORDER BY f.failed_at DESC,f.id LIMIT $5`, tenant, flowName, after, before, flowFailuresPage+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scanFlowFailure(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, v)
	}
	if len(page.Items) > flowFailuresPage {
		page.Items, page.More = page.Items[:flowFailuresPage], true
	}
	return page, rows.Err()
}

func deleteFlowFailure(ctx context.Context, tx pgx.Tx, tenant, id string) error {
	tag, err := tx.Exec(ctx, "DELETE FROM sc_flow.interview_failures WHERE tenant_id=$1 AND id=$2", tenant, id)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	return errNoLogEntry
}

// serveFlowErrorEmail is candidate/flowErrorEmail: who gets flow error emails.
func serveFlowErrorEmail(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string) {
	if !flowLogAccess(p, w, rest, 0) || !method(w, r, "GET", "PUT") {
		return
	}
	ctx := r.Context()
	out := flowErrorEmail{Recipients: []string{}}
	var err error
	if r.Method == "GET" {
		err = readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) error {
			e := tx.QueryRow(ctx, "SELECT coalesce(error_recipients,'{}') FROM sc_flow.settings WHERE tenant_id=$1", p.Tenant).Scan(&out.Recipients)
			if errors.Is(e, pgx.ErrNoRows) {
				return nil
			}
			return e
		})
	} else {
		var in flowErrorEmail
		if err = readRuleBody(r, &in); err == nil {
			out.Recipients, err = checkErrorRecipients(in.Recipients)
		}
		if err == nil {
			err = s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) error {
				_, e := sc.tx.Exec(ctx, `INSERT INTO sc_flow.settings(tenant_id,error_recipients) VALUES($1,$2)
 ON CONFLICT(tenant_id) DO UPDATE SET error_recipients=excluded.error_recipients`, p.Tenant, out.Recipients)
				return e
			})
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// checkErrorRecipients drops repeated addresses and refuses a missing list,
// anything but bare addresses, and more than the limit.
func checkErrorRecipients(list []string) ([]string, error) {
	if list == nil {
		return nil, invalid("INVALID_INPUT", "recipients must be a list of email addresses")
	}
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, a := range list {
		if !bareAddress(a) {
			return nil, invalid("INVALID_INPUT", "Each recipient must be one email address without a name")
		}
		if key := strings.ToLower(a); !seen[key] {
			seen[key] = true
			out = append(out, a)
		}
	}
	if len(out) > flowErrorRecipientsMax {
		return nil, invalid("INVALID_INPUT", "There can be at most 20 recipients")
	}
	return out, nil
}
