package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// RunScheduled starts each interview with the stored record and system access.
func RunScheduled(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, recs []map[string]any, now time.Time) ([]Result, error) {
	ctx = context.WithValue(ctx, scheduledTimeKey{}, now)
	return runBatch(ctx, tx, g, o, make([]map[string]json.RawMessage, len(recs)), recs, now)
}

func runMode(g *flow.Graph, inherited records.SaveMode) records.SaveMode {
	switch g.RunInMode {
	case "SystemModeWithSharing":
		return records.ModeSystemWithSharing
	case "SystemModeWithoutSharing":
		return records.ModeSystem
	default:
		return inherited
	}
}

func runBatch(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, inputs []map[string]json.RawMessage, recs []map[string]any, now time.Time) ([]Result, error) {
	out := make([]Result, len(inputs))
	guids := make([]string, len(inputs))
	mode := runMode(g, records.ModeUser)
	if recs != nil {
		mode = records.ModeSystem
	}
	failed, err := tx.Retry(ctx, len(inputs), func(ctx context.Context, attempt *records.Tx, failed map[int]error) error {
		ctx, a := attempt.Automation(ctx)
		// Each attempt replays from the start, so it gets the whole step budget, as it gets fresh limits.
		r := runner{origin: o, ctx: ctx, q: attempt.FormulaQuerier(), g: g, now: now, auto: a, mode: mode, scheduled: recs, scheduledLimits: recs != nil}
		r.attempt(inputs, guids, failed, out)
		if r.err != nil {
			return r.err
		}
		if r.limited {
			return &records.LimitError{Message: limitMessage}
		}
		chunk := &records.ChunkError{}
		for _, i := range r.members {
			if len(i.result.Errors) > 0 {
				chunk.Failures = append(chunk.Failures, records.MasterFailure{Rows: []int{i.index}, Err: interviewError{i.result}})
			}
		}
		if len(chunk.Failures) > 0 {
			return chunk
		}
		err := attempt.EndChunk(ctx)
		var limit *records.LimitError
		if errors.As(err, &limit) && len(r.members) > 0 {
			r.limit(r.members[0])
			for _, i := range r.members {
				out[i.index] = i.result
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	for j, e := range failed {
		var failure interviewError
		var limit *records.LimitError
		switch {
		case errors.As(e, &failure):
			out[j] = failure.result
		case errors.As(e, &limit):
			if len(out[j].Errors) == 0 || out[j].Errors[0].Message != limitMessage && out[j].Errors[0].Message != terminatedMessage {
				i := interview{}
				i.fail("UNKNOWN_EXCEPTION", terminatedMessage)
				out[j] = i.result
			}
		default:
			i := interview{}
			var api *records.APIError
			if errors.As(e, &api) {
				i.fail(api.Code, api.Message)
			} else {
				i.fail("UNKNOWN_EXCEPTION", e.Error())
			}
			out[j] = i.result
		}
	}
	o.report(tx, out, guids, now)
	return out, nil
}

const terminatedMessage = "This interview has been terminated as another interview in the same bulk execution request failed with the following error: " + limitMessage

type interviewError struct{ result Result }

func (e interviewError) Error() string { return e.result.Errors[0].Message }

func (r *runner) fault(n *flow.Node, i *interview, code, message string) {
	if n.Fault == "" || code == "SELF_RESCHEDULING_ASYNC_PATH" {
		i.fail(code, message)
		return
	}
	r.store(i, "$Flow.FaultMessage", value.Text(message))
	i.next = n.Fault
}
func (r *runner) reserve(g group, q, d, rows int) bool {
	return r.reservationOK(g, r.auto.Reserve(q, d, rows))
}

func (r *runner) reservationOK(g group, err error) bool {
	if err == nil {
		return true
	}
	if r.ctx.Value(processContextKey{}) != nil && g.node.Fault == "" {
		r.err = err
		return false
	}
	if g.node.Fault == "" || r.scheduledLimits {
		r.limit(g.members[0])
		return false
	}
	for _, i := range g.members {
		r.fault(g.node, i, "LIMIT_EXCEEDED", err.Error())
	}
	return false
}

func (r *runner) recordError(g group, err error) {
	var limit *records.LimitError
	if errors.As(err, &limit) {
		// A process can re-enter the save pipeline until it hits the save depth.
		if r.g.IsProcess() || r.ctx.Value(processContextKey{}) != nil {
			r.err = limit
			return
		}
		r.limit(g.members[0])
		return
	}
	var api *records.APIError
	if !errors.As(err, &api) || api.Status >= 500 {
		r.err = err
		return
	}
	for _, i := range g.members {
		r.fault(g.node, i, api.Code, api.Message)
	}
}

func rowMessage(n *flow.Node, api *records.APIError, data map[string]any, obj metadata.Object) string {
	detail := strings.TrimSuffix(api.Message, ".")
	if len(api.Fields) > 0 {
		switch api.Code {
		case "REQUIRED_FIELD_MISSING":
			detail = "Required fields are missing: [" + strings.Join(api.Fields, ", ") + "]"
		case "STRING_TOO_LONG":
			for _, f := range obj.Fields {
				if f.Name == api.Fields[0] {
					detail = fmt.Sprintf("%s: data value too large: %v (max length=%d)", f.Label, data[f.Name], f.Length)
					break
				}
			}
		}
	}
	guide := "SOAP API Developer Guide"
	if n.Fault != "" {
		guide = "<a href='https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_concepts_core_data_objects.htm#'>" + guide + "</a>"
	}
	return fmt.Sprintf("This error occurred when the flow tried to %s records: %s: %s. You can look up ExceptionCode values in the %s.", n.Record.Op, api.Code, detail, guide)
}
