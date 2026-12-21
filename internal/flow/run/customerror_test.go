package run

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// customBefore activates a before-save Account flow whose start leads to Step.
func customBefore(t *testing.T, f *recordFixture, name, entry, body string) {
	t.Helper()
	xml := fmt.Sprintf("<Flow><label>Label %s</label><processType>AutoLaunchedFlow</processType><start><object>Account</object><triggerType>RecordBeforeSave</triggerType><recordTriggerType>CreateAndUpdate</recordTriggerType>%s<connector><targetReference>Step</targetReference></connector></start>%s</Flow>", name, entry, body)
	activateBefore(t, f, name, xml)
}

// customElement is a Custom Error element with these messages.
func customElement(name string, messages ...string) string {
	return "<customErrors><name>" + name + "</name><label>" + name + "</label><locationX>0</locationX><locationY>0</locationY>" + strings.Join(messages, "") + "</customErrors>"
}

func windowMessage(text string) string {
	return "<customErrorMessages><errorMessage>" + text + "</errorMessage><isFieldError>false</isFieldError></customErrorMessages>"
}

func fieldMessage(text, field string) string {
	return "<customErrorMessages><errorMessage>" + text + "</errorMessage><fieldSelection>" + field + "</fieldSelection><isFieldError>true</isFieldError></customErrorMessages>"
}

// saveInUnit runs one save in a unit of its own, as TestUnhandledFaultRollsBack
// does, so a failed save rolls back everything it wrote.
func saveInUnit(t *testing.T, f *recordFixture, save func(context.Context, *records.Tx) error) error {
	t.Helper()
	_, err := f.tx.Retry(t.Context(), 1, func(ctx context.Context, attempt *records.Tx, _ map[int]error) error {
		return save(ctx, attempt)
	})
	return err
}

func createIn(object string, data map[string]any) func(context.Context, *records.Tx) error {
	return func(ctx context.Context, tx *records.Tx) error {
		_, err := tx.Create(ctx, object, data)
		return err
	}
}

func describeAPI(api *records.APIError) string {
	if api == nil {
		return "<nil>"
	}
	s := fmt.Sprintf("{%d %s %q %#v}", api.Status, api.Code, api.Message, api.Fields)
	for _, more := range api.Additional {
		s += " + " + describeAPI(more)
	}
	return s
}

func wantSaveError(t *testing.T, err error, want *records.APIError) {
	t.Helper()
	var api *records.APIError
	if !errors.As(err, &api) {
		t.Fatalf("save error = %#v, want %s", err, describeAPI(want))
	}
	if !reflect.DeepEqual(api, want) {
		t.Fatalf("save error = %s, want %s", describeAPI(api), describeAPI(want))
	}
}

func customRows(t *testing.T, f *recordFixture, object string, want int) {
	t.Helper()
	res, err := f.tx.Query(t.Context(), "SELECT Id FROM "+object, soql.Options{})
	check(t, err)
	if len(res.Records) != want {
		t.Fatalf("%s rows = %v, want %d", object, res.Records, want)
	}
}

func TestBeforeSaveCustomError(t *testing.T) {
	f := recordProbe(t)
	entry := "<filters><field>Name</field><operator>StartsWith</operator><value><stringValue>Blocked</stringValue></value></filters>"
	customBefore(t, f, "Gate", entry, customElement("Step", windowMessage("Blocked {!$Record.Name}"), fieldMessage("Describe it", "Description")))
	gate := func(name string) *records.APIError {
		return &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "Blocked " + name, Fields: []string{}, Additional: []*records.APIError{
			{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "Describe it", Fields: []string{"Description"}},
		}}
	}
	err := saveInUnit(t, f, createIn("Account", map[string]any{"Name": "Blocked acme"}))
	wantSaveError(t, err, gate("Blocked acme"))
	customRows(t, f, "Account", 0)

	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "Open"})
	check(t, err)
	err = saveInUnit(t, f, func(ctx context.Context, tx *records.Tx) error {
		return tx.Update(ctx, "Account", id, map[string]any{"Name": "Blocked later"})
	})
	wantSaveError(t, err, gate("Blocked later"))
	if row := accountRow(t, f); row["Name"] != "Open" {
		t.Fatalf("stored Name = %v, want Open", row["Name"])
	}
}

func TestCustomErrorMessageSeesAssignments(t *testing.T) {
	f := recordProbe(t)
	body := `<assignments><name>Step</name><assignmentItems><assignToReference>$Record.Description</assignToReference><operator>Assign</operator><value><stringValue>set by flow</stringValue></value></assignmentItems><connector><targetReference>Stop</targetReference></connector></assignments>` +
		customElement("Stop", windowMessage("Saw {!$Record.Description}"))
	customBefore(t, f, "Seen", "", body)
	err := saveInUnit(t, f, createIn("Account", map[string]any{"Name": "acme", "Description": "typed by user"}))
	wantSaveError(t, err, &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "Saw set by flow", Fields: []string{}})
	customRows(t, f, "Account", 0)
}

func TestCustomErrorErrorShapes(t *testing.T) {
	ce := &CustomError{API: &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "m", Fields: []string{}}}
	for _, err := range []error{ce, fmt.Errorf("wrapped: %w", ce)} {
		if got := beforeSaveError("L", err); got != ce.API {
			t.Fatalf("beforeSaveError(%v) = %#v, want the element's error unchanged", err, got)
		}
		if got := afterSaveError("L", err); got != ce.API {
			t.Fatalf("afterSaveError(%v) = %#v, want the element's error unchanged", err, got)
		}
	}
	prefix := "We can't save this record because the “L” process failed. Give your Salesforce admin these details. "
	fault := &FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: "Division by zero"}
	if got, want := beforeSaveError("L", fault), (&records.APIError{Status: 400, Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: prefix + "Division by zero", Fields: []string{}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("beforeSaveError(fault) = %#v", got)
	}
	if got, want := afterSaveError("L", fault), (&records.APIError{Status: 400, Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: prefix + "CANNOT_EXECUTE_FLOW_TRIGGER: Division by zero", Fields: []string{}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("afterSaveError(fault) = %#v", got)
	}
}

// TestCustomErrorStopsLaterFlows: the save ends at the first Custom Error, so
// a later flow adds no message, before or after the save (D86-05, D86-06).
func TestCustomErrorStopsLaterFlows(t *testing.T) {
	for _, trigger := range []string{"RecordBeforeSave", "RecordAfterSave"} {
		t.Run(trigger, func(t *testing.T) {
			f := afterProbe(t)
			for i, name := range []string{"First", "Second"} {
				activateBefore(t, f, name, fmt.Sprintf("<Flow><label>%s</label><processType>AutoLaunchedFlow</processType><triggerOrder>%d</triggerOrder><start><object>Account</object><triggerType>%s</triggerType><recordTriggerType>Create</recordTriggerType><connector><targetReference>Step</targetReference></connector></start>%s</Flow>",
					name, i+1, trigger, customElement("Step", windowMessage(name+" stops"))))
			}
			err := saveInUnit(t, f, createIn("Account", map[string]any{"Name": "acme"}))
			wantSaveError(t, err, &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "First stops", Fields: []string{}})
			customRows(t, f, "Account", 0)
		})
	}
}
