package run

import (
	"errors"
	"time"

	"salescompel/internal/records"
)

// Origin identifies the top-level flow across subflow calls.
type Origin struct {
	DefinitionID, VersionID, FlowName string
	Version                           int
	Source                            string
	RecordIDs                         []string
}

// Failure describes one failed interview, including failures before execution starts.
func (o Origin) Failure(index int, guid string, e Error, now time.Time) records.FlowFailure {
	var id string
	if index < len(o.RecordIDs) {
		id = o.RecordIDs[index]
	}
	if guid == "" {
		guid = newInterviewGUID()
	}
	return records.FlowFailure{
		DefinitionID: o.DefinitionID, VersionID: o.VersionID, FlowName: o.FlowName, Version: o.Version,
		Source: o.Source, RecordID: id, Element: e.Element, ElementKind: e.ElementKind,
		Code: e.StatusCode, Message: e.Message, InterviewGUID: guid, At: now,
	}
}

func (o Origin) report(tx *records.Tx, out []Result, guids []string, now time.Time) {
	// The action rejects the entire input list before starting any interview.
	if tx == nil || o.Source == "api" && len(out) > maxRequests {
		return
	}
	for j, r := range out {
		if len(r.Errors) == 0 {
			continue
		}
		e := r.Errors[0]
		if e.StatusCode == "INVALID_INPUT" && e.Element == "" {
			continue
		}
		tx.AddFlowFailure(o.Failure(j, guids[j], e, now))
	}
}

func (f triggerFlow) origin(row records.SlotRow, source string) Origin {
	o := Origin{DefinitionID: f.definitionID, VersionID: f.versionID, Version: f.version, FlowName: f.name, Source: source}
	if row.Op() != "create" {
		o.RecordIDs = []string{row.ID()}
	}
	return o
}

func (o Origin) triggerFault(a *records.Automation, i *interview, err error, now time.Time) {
	if err == nil || a == nil {
		return
	}
	var f *FlowError
	var l *records.LimitError
	var e Error
	switch {
	case errors.As(err, &f):
		e = Error{f.Code, f.Message, f.Element, f.ElementKind}
	case errors.As(err, &l):
		e = Error{"LIMIT_EXCEEDED", l.Error(), i.element, i.elementKind}
		if len(i.result.Errors) > 0 {
			e = i.result.Errors[0]
		}
	default:
		return
	}
	a.AddFlowFailure(o.Failure(0, i.guid, e, now))
}
