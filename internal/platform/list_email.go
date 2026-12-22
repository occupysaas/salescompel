package platform

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mail"
	"salescompel/internal/mail/gate"
	"salescompel/internal/recordid"
)

// listEmailMaxPeople is the most people one list email may name (D80-16).
const listEmailMaxPeople = 200

// listEmailOverview is how many lists the overview shows, newest first,
// without paging (D80-16).
const listEmailOverview = 50

// listEmailPrefix is the key prefix of a list email's ID. It is assumed to
// match the reference product's ListEmail key prefix and was not checked
// against a source; no ListEmail object exists here (G80-11).
const listEmailPrefix = "0XB"

// testHookListEmailStore, when set, runs after the requestId was found free
// and before the list's row is stored.
var testHookListEmailStore func()

// Recipient reasons of D80-17. A missing, foreign and hidden record all give
// listNotFound; a bounce the sender can't read gives listNotEligible.
const (
	listNotFound    = "not-found"
	listNoAddress   = "no-address"
	listOptedOut    = "opted-out"
	listBounced     = "bounced"
	listNotEligible = "not-eligible"
)

var listEmailRequestID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

var (
	errListEmailOff        = problem(http.StatusBadRequest, errEmailOff.StatusCode, errEmailOff.Message)
	errListEmailLevel      = problem(http.StatusForbidden, errEmailLevel.StatusCode, errEmailLevel.Message)
	errListEmailPermission = problem(http.StatusForbidden, errEmailPermission.StatusCode, errEmailPermission.Message)
	// MASS_MAIL_LIMIT_EXCEEDED is the documented code for this limit (D80-18).
	errListEmailLimit     = invalid("MASS_MAIL_LIMIT_EXCEEDED", "The list email would pass the organization's daily limit for list email.")
	errListEmailReused    = invalid("INVALID_INPUT", "This requestId was already used for another list email.")
	errListEmailNotFound  = problem(http.StatusNotFound, "NOT_FOUND", "The requested resource does not exist")
	errListEmailTemplate  = invalid("INVALID_INPUT", "Only Classic text, HTML and custom email templates can be sent as a list email.")
	errListEmailRequestID = invalid("INVALID_INPUT", "requestId must be 8 to 64 letters, digits or hyphens.")
	errListEmailObject    = invalid("INVALID_INPUT", "object must be Contact or Lead.")
	errListEmailCount     = invalid("INVALID_INPUT", "recipientIds must hold 1 to 200 IDs.")
	errListEmailPersonID  = invalid("MALFORMED_ID", "Each recipient ID must be a Contact or Lead ID of the list's object.")
)

// listEmailInput is the body of POST candidate/listEmails.
type listEmailInput struct {
	RequestID    string   `json:"requestId"`
	Object       string   `json:"object"`
	TemplateID   string   `json:"templateId"`
	RecipientIDs []string `json:"recipientIds"`
}

// listEmailRequest is a checked input: recipient IDs normalized to 18
// characters, each once, in the order first given.
type listEmailRequest struct {
	requestID, object, templateID string
	people                        []string
	hash                          []byte
}

// listRecipient is one person of a list and why they are skipped ("" when
// they are to be sent to).
type listRecipient struct {
	ID     string  `json:"id"`
	Status string  `json:"status"`
	Reason *string `json:"reason"`
}

// listEmailView is a list as the API shows it. It holds IDs, states and
// reasons, never an address (D80-21).
type listEmailView struct {
	ID          string `json:"id"`
	RequestID   string `json:"requestId"`
	Object      string `json:"object"`
	TemplateID  string `json:"templateId"`
	CreatedByID string `json:"createdById"`
	CreatedDate string `json:"createdDate"`
	Status      string `json:"status"`
	Total       int    `json:"total"`
	Pending     int    `json:"pending"`
	Queued      int    `json:"queued"`
	Sent        int    `json:"sent"`
	Failed      int    `json:"failed"`
	Skipped     int    `json:"skipped"`
	Unknown     int    `json:"unknown"`
}

// listEmailDetail is a list with a status and reason per person, by ID.
type listEmailDetail struct {
	listEmailView
	Recipients []listRecipient `json:"recipients"`
}

// checkListEmail checks the body and normalizes its IDs. The template ID is
// checked when the template is read.
func checkListEmail(p Principal, in listEmailInput) (listEmailRequest, error) {
	if !listEmailRequestID.MatchString(in.RequestID) {
		return listEmailRequest{}, errListEmailRequestID
	}
	if in.Object != "Contact" && in.Object != "Lead" {
		return listEmailRequest{}, errListEmailObject
	}
	if len(in.RecipientIDs) < 1 || len(in.RecipientIDs) > listEmailMaxPeople {
		return listEmailRequest{}, errListEmailCount
	}
	r := listEmailRequest{requestID: in.RequestID, object: in.Object, templateID: in.TemplateID}
	if n, err := recordid.Normalize("00X", in.TemplateID); err == nil {
		r.templateID = n
	}
	for _, id := range in.RecipientIDs {
		n, err := recordid.Normalize("", id)
		if object, ok := objectOf(p, id); err != nil || !ok || object != in.Object {
			return listEmailRequest{}, errListEmailPersonID
		}
		if !slices.Contains(r.people, n) {
			r.people = append(r.people, n)
		}
	}
	r.hash = listEmailHash(r.object, r.templateID, r.people)
	return r, nil
}

// listEmailHash is the SHA-256 of what a request asks for: the object, the
// template and the set of people, so a repeat in another order is the same.
func listEmailHash(object, templateID string, people []string) []byte {
	sorted := slices.Sorted(slices.Values(people))
	h := sha256.New()
	for _, part := range append([]string{object, templateID}, sorted...) {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return h.Sum(nil)
}

func canSendList(p Principal) bool {
	return p.Perms.System().EmailSingle && p.Perms.Object("Task").Create && p.Perms.Object("EmailMessage").Create
}

// CreateListEmail stores a list email in the order of Plan 80, Task 10: email
// on, access level, permission, body (bodyErr is its parse error), template,
// people, store, charge. The rows and the charge are one transaction, and the
// charge is its last write. The same request again returns the stored list.
func (s *Store) CreateListEmail(ctx context.Context, p Principal, sender mail.Sender, in listEmailInput, bodyErr error, now time.Time) (listEmailDetail, error) {
	if sender == nil || !sender.Enabled() {
		return listEmailDetail{}, errListEmailOff
	}
	var out listEmailDetail
	// Read committed: after the unique key decided a race, the loser's next
	// statement sees the winner's committed list.
	err := s.withinTx(ctx, p, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(s *Store, p Principal) error {
		if err := gate.Check(ctx, s.tx, p.Tenant, gate.User); err != nil {
			if errors.Is(err, gate.ErrBlocked) {
				return errListEmailLevel
			}
			return err
		}
		if !canSendList(p) {
			return errListEmailPermission
		}
		if bodyErr != nil {
			return bodyErr
		}
		req, err := checkListEmail(p, in)
		if err != nil {
			return err
		}
		if id, found, err := sameListEmail(ctx, s.tx, p, req); err != nil || found {
			if err == nil {
				out, err = readListEmail(ctx, s.tx, p.Tenant, p.User, false, id)
			}
			return err
		}
		if err := listTemplate(ctx, s, p, req.templateID); err != nil {
			return err
		}
		people, err := listEligibility(ctx, s, p, req.object, req.people)
		if err != nil {
			return err
		}
		if testHookListEmailStore != nil {
			testHookListEmailStore()
		}
		id, stored, err := insertListEmail(ctx, s.tx, p, req, now)
		if err != nil {
			return err
		}
		if !stored {
			// An equal request committed first: the unique key decided. Nothing
			// was written here, so nothing is charged; read the winner's list.
			id, found, err := sameListEmail(ctx, s.tx, p, req)
			if err == nil && !found {
				err = errors.New("list email: the request's list is missing")
			}
			if err != nil {
				return err
			}
			out, err = readListEmail(ctx, s.tx, p.Tenant, p.User, false, id)
			return err
		}
		pending, err := insertListRecipients(ctx, s.tx, p.Tenant, id, people, now)
		if err != nil {
			return err
		}
		// The last write: it locks the day's usage row until the commit.
		charged, err := reserveMassEmails(ctx, s.tx, p.Tenant, pending, now)
		if err != nil {
			return err
		}
		if !charged {
			return errListEmailLimit
		}
		out, err = readListEmail(ctx, s.tx, p.Tenant, p.User, false, id)
		return err
	})
	return out, err
}

// sameListEmail finds the sender's list with req's requestId. It is found
// only with the same content; other content refuses.
func sameListEmail(ctx context.Context, tx pgx.Tx, p Principal, req listEmailRequest) (string, bool, error) {
	var id string
	var hash []byte
	err := tx.QueryRow(ctx, "SELECT id,request_hash FROM sc_flow.list_emails WHERE tenant_id=$1 AND created_by=$2 AND request_id=$3",
		p.Tenant, p.User, req.requestID).Scan(&id, &hash)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", false, nil
	case err != nil:
		return "", false, err
	case !bytes.Equal(hash, req.hash):
		return "", false, errListEmailReused
	}
	return id, true, nil
}

// listTemplate reads the template as p and refuses one that p can't read,
// that is inactive, or that isn't a Classic text, HTML or custom template.
func listTemplate(ctx context.Context, s *Store, p Principal, id string) error {
	tpl, err := readTemplate(ctx, s.recordTx(p), id)
	if err != nil {
		return err
	}
	if tpl == nil || tpl["IsActive"] != true {
		return invalid("INVALID_INPUT", "email template id not found: "+id)
	}
	if ui, _ := tpl["UiType"].(string); ui == "SFX" || ui == "SFX_Sample" {
		return invalid(errLightningTemplate.StatusCode, errLightningTemplate.Message)
	}
	switch tpl["TemplateType"] {
	case "text", "html", "custom":
		return nil
	case "visualforce":
		return invalid(errVisualforceTemplate.StatusCode, errVisualforceTemplate.Message)
	}
	return errListEmailTemplate
}

// insertListEmail stores the list's row in the tenant's transaction. stored
// is false when the sender's requestId is already taken: an equal request
// won the unique key, and nothing was written.
func insertListEmail(ctx context.Context, tx pgx.Tx, p Principal, req listEmailRequest, now time.Time) (id string, stored bool, err error) {
	if id, err = recordid.New(listEmailPrefix); err != nil {
		return "", false, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO sc_flow.list_emails(tenant_id,id,created_by,request_id,request_hash,object,template_id,charged_day,created_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8::date,$9) ON CONFLICT (tenant_id,created_by,request_id) DO NOTHING RETURNING id`,
		p.Tenant, id, p.User, req.requestID, req.hash, req.object, req.templateID, emailDayOf(now), now).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}

// insertListRecipients stores one row per person, pending or skipped with
// its reason, and returns how many are pending.
func insertListRecipients(ctx context.Context, tx pgx.Tx, tenant, list string, people []listRecipient, now time.Time) (int, error) {
	ids, states, reasons := make([]string, len(people)), make([]string, len(people)), make([]string, len(people))
	pending := 0
	for i, r := range people {
		ids[i], states[i] = r.ID, r.Status
		if r.Reason != nil {
			reasons[i] = *r.Reason
		}
		if r.Status == "pending" {
			pending++
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO sc_flow.list_email_recipients(tenant_id,list_email_id,person_id,status,reason,due_at,updated_at)
		SELECT $1,$2,u.person,u.status,nullif(u.reason,''),$3,$3 FROM unnest($4::text[],$5::text[],$6::text[]) AS u(person,status,reason)`,
		tenant, list, now, ids, states, reasons)
	return pending, err
}

// listEmailVisible says whether p sees every list of the tenant (D80-21).
// Anyone else sees only their own.
func listEmailVisible(p Principal) bool {
	perms := p.Perms.System()
	return perms.ViewAllData || perms.ModifyAllData
}
