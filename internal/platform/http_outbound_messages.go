package platform

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/outbound"
	"salescompel/internal/workflow"
)

// Setup endpoints of outbound messages (Plan 98): candidate/outboundMessages.
// The definition comes from a deploy and can't be changed here (G98-05), only
// the switch (D98-04).

// outboundMessageItem is one message of the list. Label, endpoint and user are
// "" when the stored definition can't be read.
type outboundMessageItem struct {
	ID       string `json:"id"`
	Object   string `json:"object"`
	Name     string `json:"name"`
	Label    string `json:"label"`
	Endpoint string `json:"endpoint"`
	User     string `json:"user"`
	Sending  bool   `json:"sending"`
	Runs     bool   `json:"runs"`
	Waiting  int    `json:"waiting"`
	Failed   int    `json:"failed"`
}

type outboundMessageProblem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type outboundMessageRule struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

type outboundMessageFlow struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	Active  bool   `json:"active"`
	Waiting bool   `json:"waiting"`
}

// outboundMessageDetail adds the definition as stored, why the message can't be
// sent, and what uses it. No list is ever null.
type outboundMessageDetail struct {
	outboundMessageItem
	Description        string                   `json:"description"`
	APIVersion         string                   `json:"apiVersion"`
	Fields             []string                 `json:"fields"`
	IncludeSessionID   bool                     `json:"includeSessionId"`
	UseDeadLetterQueue bool                     `json:"useDeadLetterQueue"`
	Protected          bool                     `json:"protected"`
	Problems           []outboundMessageProblem `json:"problems"`
	Rules              []outboundMessageRule    `json:"rules"`
	Flows              []outboundMessageFlow    `json:"flows"`
}

// outboundMessageStored is a message with what the answers are built from.
// object is empty when the object is gone.
type outboundMessageStored struct {
	item     outboundMessageItem
	set      workflow.Set
	def      workflow.OutboundMessage
	object   metadata.Object
	problems []workflow.OutboundProblem
}

func outboundMessageNotFound() error {
	return problem(404, "NOT_FOUND", "Outbound message not found")
}

// outboundMessagesStored reads the message id, or every message when it is "".
// A row whose definition an older server deleted (D98-04) is left out.
func outboundMessagesStored(ctx context.Context, tx pgx.Tx, p Principal, id string) ([]outboundMessageStored, error) {
	rows, err := tx.Query(ctx, `SELECT m.id,m.sobject_type,m.name,m.sending,n.waiting,n.failed FROM sc_flow.outbound_messages m
 CROSS JOIN LATERAL (SELECT count(*) FILTER (WHERE d.state<>'failed') AS waiting,count(*) FILTER (WHERE d.state='failed') AS failed
  FROM sc_flow.outbound_deliveries d WHERE d.tenant_id=$1 AND d.message_id=m.id) n
 WHERE m.tenant_id=$1 AND ($2::text='' OR m.id=$2) AND EXISTS(SELECT FROM sc_setup.workflow_actions a
  WHERE a.tenant_id=$1 AND a.kind='OutboundMessage' AND lower(a.sobject_type)=lower(m.sobject_type) AND lower(a.name)=lower(m.name))
 ORDER BY m.sobject_type COLLATE "C",m.name COLLATE "C"`, p.Tenant, id)
	if err != nil {
		return nil, err
	}
	var out []outboundMessageStored
	var item outboundMessageItem
	if _, err = pgx.ForEachRow(rows, []any{&item.ID, &item.Object, &item.Name, &item.Sending, &item.Waiting, &item.Failed}, func() error {
		out = append(out, outboundMessageStored{item: item})
		return nil
	}); err != nil {
		return nil, err
	}
	sets := map[string]workflow.Set{}
	for i := range out {
		key := strings.ToLower(out[i].item.Object)
		set, ok := sets[key]
		if !ok {
			if set, err = workflow.Load(ctx, tx, out[i].item.Object); err != nil {
				return nil, err
			}
			sets[key] = set
		}
		out[i].check(p.Catalog, set)
	}
	return out, nil
}

// check fills in the definition from set and whether it can be sent by the
// request's own catalog. The stored result of the last check isn't read,
// because an older server may have left it behind (D98-19).
func (m *outboundMessageStored) check(snap *metadata.Snapshot, set workflow.Set) {
	m.set, m.def = set, workflow.OutboundMessage{Name: m.item.Name, Invalid: true}
	for name, def := range set.Messages {
		if strings.EqualFold(name, m.item.Name) {
			m.def = def
		}
	}
	m.item.Label, m.item.Endpoint, m.item.User = m.def.Label, m.def.Endpoint, m.def.User
	object, err := snap.Object(m.item.Object)
	if err != nil {
		m.problems = []workflow.OutboundProblem{{Code: workflow.OutboundIncomplete, Message: "The object of the message does not exist"}}
		return
	}
	m.object = object
	m.item.Runs, m.problems = workflow.CheckOutbound(snap, object, m.def)
}

func outboundMessageFind(ctx context.Context, tx pgx.Tx, p Principal, id string) (outboundMessageStored, error) {
	if id == "" { // It would read every message.
		return outboundMessageStored{}, outboundMessageNotFound()
	}
	found, err := outboundMessagesStored(ctx, tx, p, id)
	if err != nil {
		return outboundMessageStored{}, err
	}
	if len(found) == 0 {
		return outboundMessageStored{}, outboundMessageNotFound()
	}
	return found[0], nil
}

func outboundMessageList(ctx context.Context, tx pgx.Tx, p Principal) (any, error) {
	stored, err := outboundMessagesStored(ctx, tx, p, "")
	if err != nil {
		return nil, err
	}
	items := make([]outboundMessageItem, 0, len(stored))
	for _, m := range stored {
		items = append(items, m.item)
	}
	return map[string]any{"items": items}, nil
}

func outboundMessageView(ctx context.Context, tx pgx.Tx, p Principal, id string) (any, error) {
	m, err := outboundMessageFind(ctx, tx, p, id)
	if err != nil {
		return nil, err
	}
	out := outboundMessageDetail{outboundMessageItem: m.item, Description: m.def.Description, APIVersion: m.def.APIVersion,
		Fields: append([]string{}, m.def.Fields...), IncludeSessionID: m.def.IncludeSession, UseDeadLetterQueue: m.def.DeadLetter,
		Protected: m.def.Protected, Problems: []outboundMessageProblem{}, Rules: outboundMessageRules(m.set, m.item.Name), Flows: []outboundMessageFlow{}}
	for _, x := range m.problems {
		out.Problems = append(out.Problems, outboundMessageProblem{Code: x.Code, Message: x.Message})
	}
	flows, err := metadeploy.FlowsWithMessage(ctx, tx, p.Tenant, m.item.Object, m.item.Name)
	if err != nil {
		return nil, err
	}
	for _, f := range flows {
		out.Flows = append(out.Flows, outboundMessageFlow{Name: f.Name, Version: f.Version, Active: f.Active, Waiting: f.Waiting})
	}
	return out, nil
}

// outboundMessageRules lists the rules that send the message, at once or at a
// later time.
func outboundMessageRules(set workflow.Set, name string) []outboundMessageRule {
	sends := func(refs []workflow.ActionRef) bool {
		return slices.ContainsFunc(refs, func(a workflow.ActionRef) bool {
			return a.Type == "OutboundMessage" && strings.EqualFold(a.Name, name)
		})
	}
	out := []outboundMessageRule{}
	for _, r := range set.Rules {
		if sends(r.Actions) || slices.ContainsFunc(r.Timed, func(t workflow.TimeTrigger) bool { return sends(t.Actions) }) {
			out = append(out, outboundMessageRule{ID: r.ID, Name: r.Name, Active: r.Active})
		}
	}
	return out
}

// outboundMessageSwitch turns a message on or off and returns its detail. A
// message that can't be sent has a switch too: the check keeps it from being
// sent, whatever the switch says.
func outboundMessageSwitch(ctx context.Context, tx pgx.Tx, p Principal, id string, on bool) (any, error) {
	if _, err := tx.Exec(ctx, "UPDATE sc_flow.outbound_messages SET sending=$3 WHERE tenant_id=$1 AND id=$2", p.Tenant, id, on); err != nil {
		return nil, err
	}
	// A row that isn't listed is a 404, which undoes the update.
	return outboundMessageView(ctx, tx, p, id)
}

// serveOutboundMessages is candidate/outboundMessages. Every route needs Modify
// All Data (D98-19).
func serveOutboundMessages(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string) {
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
		err = s.withinTx(ctx, p, serviceReadTx, func(sc *Store, p Principal) (e error) {
			out, e = outboundMessageList(ctx, sc.tx, p)
			return e
		})
	case len(rest) == 1:
		if !method(w, r, "GET", "PATCH") {
			return
		}
		if r.Method == "GET" {
			err = s.withinTx(ctx, p, serviceReadTx, func(sc *Store, p Principal) (e error) {
				out, e = outboundMessageView(ctx, sc.tx, p, rest[0])
				return e
			})
			break
		}
		var in struct {
			Sending *bool `json:"sending"`
		}
		if err = readRuleBody(r, &in); err == nil && in.Sending == nil {
			err = invalid("INVALID_INPUT", "sending must be true or false")
		}
		if err == nil {
			err = s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) (e error) {
				out, e = outboundMessageSwitch(ctx, sc.tx, p, rest[0], *in.Sending)
				return e
			})
		}
	case rest[1] == "wsdl":
		if !method(w, r, "GET") {
			return
		}
		if err = outboundMessageDownload(ctx, s, p, w, rest[0]); err == nil {
			return
		}
	default:
		err = routeNotFound()
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// outboundMessageDownload sends the WSDL of a message as an attachment. A
// message that can't be sent has none. The refusal says nothing about the
// endpoint, which can hold a token.
func outboundMessageDownload(ctx context.Context, s *Store, p Principal, w http.ResponseWriter, id string) error {
	var m outboundMessageStored
	err := s.withinTx(ctx, p, serviceReadTx, func(sc *Store, p Principal) (e error) {
		m, e = outboundMessageFind(ctx, sc.tx, p, id)
		return e
	})
	if err != nil {
		return err
	}
	refused := problem(409, "CONFLICT", "The message can't be sent, so it has no WSDL")
	if !m.item.Runs {
		return refused
	}
	columns, err := outbound.Columns(m.object, m.def.Fields)
	if err != nil {
		return refused
	}
	doc, err := outbound.WSDL(m.object.Name, columns, m.def.Endpoint)
	if err != nil {
		return refused
	}
	w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
	w.Header().Set("Content-Disposition", outboundMessageAttachment(m.item.Name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(200)
	_, _ = w.Write(doc)
	return nil
}

var outboundMessagePlainName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// outboundMessageAttachment is the Content-Disposition of a WSDL. A name with
// any other character than letters, digits and underscores never reaches the
// header.
func outboundMessageAttachment(name string) string {
	if !outboundMessagePlainName.MatchString(name) {
		name = "outbound_message"
	}
	return `attachment; filename="` + name + `.wsdl"`
}
