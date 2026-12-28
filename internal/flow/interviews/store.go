// Package interviews saves screen flow runs between steps. A step changes
// records, the saved run and its revision in one transaction, so a failed or
// repeated request can't leave them disagreeing.
package interviews

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/flow"
	"salescompel/internal/flow/richtext"
	"salescompel/internal/flow/run"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

const (
	runningTTL = 24 * time.Hour
	pausedTTL  = 90 * 24 * time.Hour
	// Longest request id and pause reason, in characters.
	maxRequestID = 255
	maxReason    = 255
)

// Caller is the signed-in user of one request. Now is the request's clock.
// Clock is the wall clock of a busy mark; nil means time.Now.
type Caller struct {
	Tenant, User string
	Catalog      *metadata.Snapshot
	Now          time.Time
	Clock        func() time.Time
}

// Run is what a step answers with. Status is "running", "paused", "finished"
// or "failed"; a finished or failed run has no screen.
type Run struct {
	ID                                    string
	Revision                              int64
	Status                                string
	FlowName, FlowLabel, RecordID, Reason string
	CreatedAt, UpdatedAt                  time.Time
	ExpiresAt                             *time.Time // set for runs in the paused list
	Screen                                *run.ScreenView
	PausedText                            []richtext.Node
	Resumed                               bool // running after a resume
	Changed                               bool // a step after the start has run
}

var (
	ErrNotFound    = errors.New("screen flow run not found")
	ErrUnavailable = errors.New("screen flow is unavailable")
)

// StaleError answers a request that named an old revision.
type StaleError struct{ Current Run }

func (*StaleError) Error() string { return "the screen flow run has changed" }

// AnswerError lists the answers a Next refused. Nothing changed.
type AnswerError struct{ Fields []run.FieldError }

func (*AnswerError) Error() string { return "the answers are not valid" }

type row struct {
	id, definition, version, status, reason, recordID string
	flowName, flowLabel                               string
	state                                             string
	revision                                          int64
	versionNumber                                     int
	resumed, stepped, haveVersion, active             bool
	created, updated                                  time.Time
	content                                           []byte
	busyToken                                         string
	busyUntil                                         *time.Time
}

const selectRow = `SELECT i.id,i.definition_id,i.version_id,i.status,i.revision,i.state,i.pause_reason,coalesce(i.record_id,''),
 i.resumed,i.stepped,i.created_at,i.updated_at,d.api_name,coalesce(nullif(v.label,''),nullif(d.label,''),d.api_name),
 coalesce(v.version_number,0),v.id IS NOT NULL,d.active_version IS NOT NULL,coalesce(v.content,''::bytea),
 coalesce(i.busy_token,''),i.busy_until
 FROM sc_flow.interviews i JOIN sc_catalog.flow_definitions d ON (d.tenant_id,d.id)=(i.tenant_id,i.definition_id)
 LEFT JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.id)=(i.tenant_id,i.version_id)
 WHERE i.tenant_id=$1 AND i.user_id=$2 AND `

func scanRow(r pgx.Row) (row, error) {
	var x row
	err := r.Scan(&x.id, &x.definition, &x.version, &x.status, &x.revision, &x.state, &x.reason, &x.recordID,
		&x.resumed, &x.stepped, &x.created, &x.updated, &x.flowName, &x.flowLabel,
		&x.versionNumber, &x.haveVersion, &x.active, &x.content, &x.busyToken, &x.busyUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return row{}, ErrNotFound
	}
	return x, err
}

func (x row) run() Run {
	r := Run{ID: x.id, Revision: x.revision, Status: x.status, FlowName: x.flowName, FlowLabel: x.flowLabel,
		RecordID: x.recordID, CreatedAt: x.created, UpdatedAt: x.updated, Changed: x.stepped, Resumed: x.status == "running" && x.resumed}
	if x.status == "paused" || r.Resumed {
		r.Reason = x.reason
		expires := x.updated.Add(pausedTTL)
		r.ExpiresAt = &expires
	}
	return r
}

// session is one locked run of the caller, ready to take a step. token is
// the busy mark of a step of a callout graph, "" when not marked; busy is set
// when another request's step of the run holds an unexpired mark.
type session struct {
	ctx         context.Context
	rtx         *records.Tx
	tx          pgx.Tx
	c           Caller
	row         row
	graph       *flow.Graph
	origin      run.Origin
	state       run.State
	token       string
	fingerprint [32]byte // of the graph the step's first segment compiled
	callouts    int      // the callouts the step has begun (BeforeCallout)
	busy        bool
}

func newSession(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, x row) *session {
	return &session{ctx: ctx, rtx: rtx, tx: tx, c: c, row: x, origin: run.Origin{DefinitionID: x.definition, VersionID: x.version,
		FlowName: x.flowName, Version: x.versionNumber, Source: "screen", RecordIDs: recordIDs(x.recordID)}}
}

func recordIDs(id string) []string {
	if id == "" {
		return nil
	}
	return []string{id}
}

// open locks the caller's run and loads its own version. A run of another
// user, or one that finished, is not found. It continues on its version even
// when another version became active, but needs the flow to be active.
func open(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, id string, statuses ...string) (*session, error) {
	x, err := scanRow(tx.QueryRow(ctx, selectRow+`i.id=$3 AND i.status=ANY($4) FOR UPDATE OF i`, c.Tenant, c.User, id, statuses))
	if err != nil {
		return nil, err
	}
	s := newSession(ctx, rtx, tx, c, x)
	return s, s.load()
}

func (s *session) load() error {
	if err := s.compile(); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(s.row.state), &s.state); err != nil {
		return fmt.Errorf("saved screen flow run %s: %w", s.row.id, err)
	}
	if n := s.graph.Nodes[s.state.Screen]; n == nil || n.Screen == nil {
		return ErrUnavailable
	}
	return nil
}

// compile compiles the run's own version with the caller's catalog.
func (s *session) compile() error {
	if !s.row.haveVersion || !s.row.active {
		return ErrUnavailable
	}
	g, report := flow.Compile(s.c.Catalog, s.row.content)
	if !report.Supported || g == nil || g.ProcessType != "Flow" {
		return ErrUnavailable
	}
	s.graph = g
	return nil
}

// present describes the run as saved. A screen that can't be described fails
// the run, unless a step of it is calling out (busy): that run is never
// failed or deleted from here, and the request is refused (ErrBusy).
func (s *session) present() (Run, error) {
	r := s.row.run()
	var err error
	if s.row.status == "paused" {
		r.PausedText, err = run.PausedText(s.ctx, s.rtx, s.graph, s.state, s.c.Now)
	} else {
		var v run.ScreenView
		if v, err = run.DescribeScreen(s.ctx, s.rtx, s.graph, s.state, s.c.Now); err == nil {
			r.Screen = &v
		}
	}
	var fe *run.FlowError
	if errors.As(err, &fe) {
		if s.busy {
			return Run{}, ErrBusy
		}
		return s.fail(fe.Code, fe.Message)
	}
	return r, err
}

// fail ends the run: it logs the failure with the screen as its element and
// deletes the row. The caller commits, so both stay.
func (s *session) fail(code, message string) (Run, error) {
	s.rtx.AddFlowFailure(s.origin.Failure(0, s.state.GUID, run.Error{StatusCode: code, Message: message,
		Element: s.state.Screen, ElementKind: "screens"}, s.c.Now))
	return s.end("failed")
}

// end deletes the row and answers for a run that is over.
func (s *session) end(status string) (Run, error) {
	if err := s.delete(); err != nil {
		return Run{}, err
	}
	s.row.status = status
	s.row.revision++
	return s.row.run(), nil
}

// delete deletes the row at the session's revision and busy mark. A row
// another request has taken over is not deleted (ErrStepLost).
func (s *session) delete() error {
	tag, err := s.tx.Exec(s.ctx, `DELETE FROM sc_flow.interviews WHERE tenant_id=$1 AND id=$2 AND user_id=$3 AND revision=$4
 AND busy_token IS NOT DISTINCT FROM nullif($5,'')`, s.c.Tenant, s.row.id, s.c.User, s.row.revision, s.token)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrStepLost
	}
	return err
}

// save stores the state, raises the revision and clears the busy mark. A row
// whose mark is not the session's is not saved (ErrStepLost).
func (s *session) save(state run.State, status, reason string, resumed, stepped bool) error {
	raw := []byte{}
	if status == "running" || status == "paused" {
		var err error
		if raw, err = json.Marshal(state); err != nil {
			return err
		}
	}
	var seen []string
	for _, v := range state.Path {
		seen = appendNew(seen, v.Screen)
	}
	var revision int64
	err := s.tx.QueryRow(s.ctx, `UPDATE sc_flow.interviews SET status=$4,state=$5,screen=$6,visited=$7,revision=revision+1,
 pause_reason=$8,resumed=$9,stepped=$10,updated_at=$11,busy_token=NULL,busy_until=NULL
 WHERE tenant_id=$1 AND id=$2 AND user_id=$3 AND busy_token IS NOT DISTINCT FROM nullif($12,'') RETURNING revision`,
		s.c.Tenant, s.row.id, s.c.User, status, string(raw), state.Screen, nonNil(seen), reason, resumed, stepped, s.c.Now, s.token).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStepLost
	}
	if err != nil {
		return err
	}
	s.token = ""
	s.row.status, s.row.state, s.row.revision, s.row.reason = status, string(raw), revision, reason
	s.row.resumed, s.row.stepped, s.row.updated, s.state = resumed, stepped, s.c.Now, state
	return nil
}

func appendNew(list []string, name string) []string {
	for _, have := range list {
		if have == name {
			return list
		}
	}
	return append(list, name)
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9]{15}([A-Za-z0-9]{3})?$`)

func startRecord(inputs map[string]json.RawMessage) string {
	var id string
	if json.Unmarshal(inputs["recordId"], &id) != nil || !idPattern.MatchString(id) {
		return ""
	}
	return id
}

// claim checks a start and claims its request id. A new claim returns its
// locked session with the graph compiled from the active version. An id
// claimed before returns the run as it stands (done), since the request that
// claimed it has finished by now, or refuses the start while a step of it
// is marked busy (ErrBusy). A running row without state is a start that
// never saved and whose mark is gone: it is deleted and the id claimed
// afresh. plain refuses a callout graph before anything changes.
func claim(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, flowName, requestID string, inputs map[string]json.RawMessage, plain bool) (*session, *Run, error) {
	if requestID == "" || !fieldtype.ValidText(requestID, maxRequestID) {
		return nil, nil, contract.Invalid("INVALID_INPUT", "requestId must be valid text of 1 to 255 characters without NUL")
	}
	v, ok, err := flow.Active(ctx, tx, flowName)
	if err != nil {
		return nil, nil, err
	}
	if !ok || v.ProcessType != "Flow" {
		return nil, nil, ErrNotFound
	}
	g, report := flow.Compile(c.Catalog, v.Content)
	if !report.Supported || g == nil {
		return nil, nil, ErrUnavailable
	}
	if plain && g.Callouts {
		return nil, nil, ErrCallouts
	}
	id, err := recordid.New("0IV")
	if err != nil {
		return nil, nil, err
	}
	insert := func() (*session, bool, error) {
		tag, err := tx.Exec(ctx, `INSERT INTO sc_flow.interviews(tenant_id,id,definition_id,version_id,user_id,status,request_id,record_id,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,'running',$6,nullif($7,''),$8,$8) ON CONFLICT (tenant_id,user_id,request_id) DO NOTHING`,
			c.Tenant, id, v.DefinitionID, v.ID, c.User, requestID, startRecord(inputs), c.Now)
		if err != nil {
			return nil, false, err
		}
		x, err := scanRow(tx.QueryRow(ctx, selectRow+`i.request_id=$3 FOR UPDATE OF i`, c.Tenant, c.User, requestID))
		if err != nil {
			return nil, false, err
		}
		return newSession(ctx, rtx, tx, c, x), tag.RowsAffected() == 1, nil
	}
	s, claimed, err := insert()
	if err != nil {
		return nil, nil, err
	}
	if !claimed {
		if err := busy(ctx, tx, c, &s.row); err != nil {
			return nil, nil, err
		}
		switch {
		case s.row.status == "running" && s.row.state == "":
			if err := s.delete(); err != nil {
				return nil, nil, err
			}
			if s, claimed, err = insert(); err != nil {
				return nil, nil, err
			}
			if !claimed {
				return nil, nil, ErrStepLost
			}
		case s.row.status == "finished" || s.row.status == "failed":
			r := s.row.run()
			return nil, &r, nil
		default:
			if err := s.load(); err != nil {
				return nil, nil, err
			}
			r, err := s.present()
			if err != nil {
				return nil, nil, err
			}
			return nil, &r, nil
		}
	}
	s.graph = g
	return s, nil, nil
}

// Start sets the inputs, runs to the first screen and saves the run. The
// request id makes a repeated or concurrent start return the same run: the
// first one claims it before running any element, the others wait for it.
// A start that ends without a screen keeps its row for a day, so the same
// request id gets the same outcome without running the flow again. A
// callout graph is refused with ErrCallouts before anything changes: it
// starts through StartCallouts.
func Start(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, flowName, requestID string, inputs map[string]json.RawMessage) (Run, error) {
	s, done, err := claim(ctx, rtx, tx, c, flowName, requestID, inputs, true)
	if err != nil || done != nil {
		return orZero(done), err
	}
	res, err := run.StartScreenView(ctx, rtx, s.graph, s.origin, inputs, c.Now)
	if err != nil {
		return Run{}, err
	}
	switch {
	case res.Err != nil && res.Err.Element == "" && (res.Err.StatusCode == "INVALID_INPUT" || res.Err.StatusCode == "BAD_VALUE"):
		if err := s.delete(); err != nil {
			return Run{}, err
		}
		return Run{}, contract.Invalid(res.Err.StatusCode, res.Err.Message)
	case res.Err != nil || res.Finished:
		status := "finished"
		if res.Err != nil {
			status = "failed"
		}
		if err := s.save(run.State{}, status, "", false, false); err != nil {
			return Run{}, err
		}
		return s.row.run(), nil
	}
	if err := s.save(res.State, "running", "", false, false); err != nil {
		return Run{}, err
	}
	r := s.row.run()
	r.Screen = res.View
	return r, nil
}

// Get returns the run as the browser should show it. A run that can't be
// described fails. A run whose step is marked busy is still shown, as saved;
// an expired mark is cleared.
func Get(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, id string) (Run, error) {
	s, err := open(ctx, rtx, tx, c, id, "running", "paused")
	if err != nil {
		return Run{}, err
	}
	if err := busy(ctx, tx, c, &s.row); errors.Is(err, ErrBusy) {
		s.busy = true
	} else if err != nil {
		return Run{}, err
	}
	return s.present()
}

// Paused lists the caller's paused and resumed runs, newest first. It reads no flow, so a
// run whose flow is gone is listed and can be deleted.
func Paused(ctx context.Context, tx pgx.Tx, c Caller) ([]Run, error) {
	list := strings.Replace(selectRow, "coalesce(v.content,''::bytea)", "''::bytea", 1) // the list needs no flow
	rows, err := tx.Query(ctx, list+`(i.status='paused' OR (i.status='running' AND i.resumed)) ORDER BY i.updated_at DESC,i.id DESC`, c.Tenant, c.User)
	if err != nil {
		return nil, err
	}
	xs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) { return scanRow(r) })
	if err != nil {
		return nil, err
	}
	out := make([]Run, len(xs))
	for i, x := range xs {
		out[i] = x.run()
	}
	return out, nil
}

// Discard deletes a running or paused run of the caller. A run whose step is
// marked busy is refused (ErrBusy) until the mark expires.
func Discard(ctx context.Context, tx pgx.Tx, c Caller, id string) error {
	var until *time.Time
	err := tx.QueryRow(ctx, `SELECT busy_until FROM sc_flow.interviews WHERE tenant_id=$1 AND user_id=$2 AND id=$3 AND status IN ('running','paused')
 FOR UPDATE`, c.Tenant, c.User, id).Scan(&until)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if until != nil && until.After(c.Now) {
		return ErrBusy
	}
	_, err = tx.Exec(ctx, `DELETE FROM sc_flow.interviews WHERE tenant_id=$1 AND user_id=$2 AND id=$3`, c.Tenant, c.User, id)
	return err
}

// Prune deletes what has been idle too long, by the given clock only: a run
// that was not paused after a day, one that finished or failed without a
// screen after a day, and a paused one after 90 days. A resumed run that
// goes a day idle returns to paused, and its 90 days start then. A run whose
// step is marked busy is kept until the mark expires, since a step of it may
// be calling out right now; an expired mark is cleared.
func Prune(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error {
	if _, err := tx.Exec(ctx, `DELETE FROM sc_flow.interviews WHERE tenant_id=$1 AND (busy_until IS NULL OR busy_until<=$4) AND
 ((status='paused' AND updated_at<=$3) OR (status IN ('finished','failed') AND updated_at<=$2) OR (status='running' AND NOT resumed AND updated_at<=$2))`,
		tenant, now.Add(-runningTTL), now.Add(-pausedTTL), now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE sc_flow.interviews SET busy_token=NULL,busy_until=NULL WHERE tenant_id=$1 AND busy_until<=$2`, tenant, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE sc_flow.interviews SET status='paused',resumed=false,revision=revision+1,updated_at=$3
 WHERE tenant_id=$1 AND status='running' AND resumed AND updated_at<=$2 AND busy_until IS NULL`, tenant, now.Add(-runningTTL), now)
	return err
}
