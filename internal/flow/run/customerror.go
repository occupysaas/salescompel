package run

import (
	"errors"

	"salescompel/internal/flow"
	"salescompel/internal/records"
)

// customErrorCode is the code a Custom Error element fails its record with.
const customErrorCode = "FIELD_CUSTOM_VALIDATION_EXCEPTION"

// CustomError ends a record-triggered interview at a Custom Error element. API
// is the finished save error: the first message, the others in Additional. It
// is the flow author's refusal, not a fault, so it is never logged.
type CustomError struct{ API *records.APIError }

func (e *CustomError) Error() string { return e.API.Error() }

// customFailure finds a Custom Error in err, also when it is wrapped, and
// returns its save error unchanged.
func customFailure(err error) (*records.APIError, bool) {
	var custom *CustomError
	if errors.As(err, &custom) && custom.API != nil {
		return custom.API, true
	}
	return nil, false
}

// customErrors evaluates the element's messages for every live member, the way
// text templates are evaluated, and ends each of those interviews with them.
func (r *runner) customErrors(n *flow.Node, m []*interview) {
	eval := r.evaluate(m)
	texts := make([][]string, len(m))
	for _, msg := range n.CustomErrors {
		values := eval.template(msg.Text)
		if r.limited || r.err != nil {
			return
		}
		for j, v := range values {
			texts[j] = append(texts[j], v.Text(v.Type()))
		}
	}
	for j, i := range m {
		if i.done() || len(texts[j]) == 0 {
			continue
		}
		var first *records.APIError
		for k, msg := range n.CustomErrors {
			fields := []string{}
			if msg.Field != "" {
				fields = []string{msg.Field}
			}
			api := &records.APIError{Status: 400, Code: customErrorCode, Message: texts[j][k], Fields: fields}
			if first == nil {
				first = api
				continue
			}
			first.Additional = append(first.Additional, api)
		}
		i.custom = &CustomError{API: first}
		// The interview ends here: Next is never followed.
		i.fail(customErrorCode, first.Message)
	}
}
