package run

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
)

type interview struct {
	screenState          *State
	element, elementKind string
	index                int
	next, guid           string
	values               map[string]value.Value
	wait                 *flow.Wait // where a process's run ended
	loops                map[string]int
	limited              bool
	size                 int
	result               Result
	custom               *CustomError // set when a Custom Error element ended the interview
}

func (i *interview) done() bool { return i.result.OK || len(i.result.Errors) > 0 }

func (i *interview) fail(code, msg string) {
	if i.limited {
		return
	}
	i.result = Result{Errors: []Error{{code, msg, i.element, i.elementKind}}}
	if code != "INVALID_INPUT" || i.element != "" {
		i.result.Outputs = map[string]any{"Flow__InterviewStatus": "Error"}
	}
}
func (r *runner) start(i *interview, in map[string]json.RawMessage) {
	if i.guid == "" {
		i.guid = newInterviewGUID()
	}
	i.next = r.g.Start
	i.loops = map[string]int{}
	i.values = map[string]value.Value{}
	parse := value.FromJSON
	if r.g.ProcessType == "Flow" {
		parse = value.FromScreenJSON
	}
	for _, name := range slices.Sorted(maps.Keys(in)) {
		res := r.g.Resources[name]
		if res == nil || !res.Input {
			i.fail("INVALID_INPUT", fmt.Sprintf("The flow doesn't have a variable with the name \"%s\", or the variable isn't available for input.", name))
			return
		}
		v, e := parse(res.Type, name, in[name])
		if e != nil {
			i.fail("INVALID_INPUT", e.Message)
			return
		}
		r.store(i, name, v)
		if r.limited {
			return
		}
	}
}

// store charges the change in size to the interview and to the call, which share one cap.
func (r *runner) store(i *interview, name string, v value.Value) {
	r.ensureBudget()
	before := i.size
	if old, ok := i.values[name]; ok {
		i.size -= old.Size()
	} else {
		i.size += len(name)
	}
	i.values[name] = v
	i.size += v.Size()
	r.bytes += i.size - before
	if i.size > maxInterviewBytes || r.bytes > maxInterviewBytes {
		r.limit(i)
	}
}
func (r *runner) global(i *interview, name string) value.Value {
	switch name {
	case "$Flow.CurrentDate":
		return value.Date(r.now.UTC().Format(time.DateOnly))
	case "$Flow.InterviewStartTime":
		if v, ok := i.values[name]; ok {
			return v
		}
		fallthrough
	case "$Flow.CurrentDateTime":
		return value.DateTime(r.now)
	case "$Flow.InterviewGuid":
		return value.Text(i.guid)
	}
	return i.values[name]
}

// Resolve defaults against the initial input values, before assignments can mutate their sources.
func (r *runner) defaults() {
	var members []*interview
	for _, i := range r.members {
		if !i.done() {
			members = append(members, i)
		}
	}
	if len(members) == 0 {
		return
	}
	eval := r.evaluate(members)
	for _, name := range slices.Sorted(maps.Keys(r.g.Resources)) {
		res := r.g.Resources[name]
		if res.Default == nil || res.Kind == flow.ChoiceResource || res.Kind == flow.ScreenInput {
			continue
		}
		for j, v := range eval.ref(name) {
			i := members[j]
			if i.done() {
				continue
			}
			if _, ok := i.values[name]; !ok {
				r.store(i, name, v)
				if r.limited {
					return
				}
			}
		}
	}
}
func (r *runner) finish(members []*interview) {
	if len(members) == 0 {
		return
	}
	if r.depth > 0 {
		eval := r.evaluate(members)
		for _, name := range r.g.Outputs {
			for j, v := range eval.ref(name) {
				i := members[j]
				if _, ok := i.values[name]; !ok {
					r.store(i, name, v)
				}
				if r.limited || r.err != nil {
					return
				}
			}
		}
		for _, i := range members {
			if !i.done() {
				i.result.OK = true
			}
		}
		return
	}
	outputs := make([]map[string]any, len(members))
	for j, i := range members {
		outputs[j] = map[string]any{"Flow__InterviewStatus": "Finished", "Flow__InterviewGuid": i.guid}
	}
	eval := r.evaluate(members)
	for _, name := range r.g.Outputs {
		for j, v := range eval.ref(name) {
			if !r.walk(members[j], value.ItemsWalked(v.Len())) {
				return
			}
			outputs[j][name] = v.Wire(r.g.Resources[name].Type)
		}
	}
	for j, i := range members {
		if !i.done() {
			i.result = Result{OK: true, Outputs: outputs[j]}
		}
	}
}
func (r *runner) set(i *interview, target string, v value.Value) {
	base, _, field := strings.Cut(target, ".")
	if !field {
		r.store(i, target, v)
		return
	}
	if _, ok := r.g.ApexRefs[target]; ok {
		r.setApex(i, base, target, v)
		return
	}
	f := r.g.Fields[target]
	typ := r.g.Resources[base].Type
	m, _ := i.values[base].Wire(typ).(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	m[f.Name] = v.Field(f)
	r.store(i, base, value.Rec(typ.Object, m))
}

func newInterviewGUID() string {
	var id [22]byte
	rand.Read(id[:])
	hexID := fmt.Sprintf("%x", id)
	return hexID[:39] + "-" + hexID[39:43]
}
