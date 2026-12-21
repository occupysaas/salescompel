package flow

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

const toStop = "<connector><targetReference>Stop</targetReference></connector>"

func customErrorXML(window string) string {
	return "<customErrors><name>Stop</name><label>Stop</label><locationX>0</locationX><locationY>0</locationY>" +
		"<customErrorMessages><errorMessage>" + window + "</errorMessage><isFieldError>false</isFieldError></customErrorMessages>" +
		"<customErrorMessages><errorMessage>Describe it</errorMessage><fieldSelection>description</fieldSelection><isFieldError>true</isFieldError></customErrorMessages>" +
		"</customErrors>"
}

func TestCustomErrorCompiles(t *testing.T) {
	snap := beforeCatalog(t)
	registerForTest(t, "customErrors")
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	for name, build := range map[string]func(string, string, string) []byte{"before": beforeXML, "after": afterXML} {
		g, r := Compile(snap, build("Create", toStop, customErrorXML("Blocked {!$Record.Name}")))
		if !r.Supported {
			t.Fatalf("%s: %+v", name, r)
		}
		n := g.Nodes["Stop"]
		if n == nil || n.Kind != "customErrors" || len(n.CustomErrors) != 2 {
			t.Fatalf("%s: %+v", name, n)
		}
		if want := (CustomMessage{Text: []Part{{Text: "Blocked "}, {Ref: "$Record.Name"}}, Field: ""}); !reflect.DeepEqual(n.CustomErrors[0], want) {
			t.Errorf("%s: window message %+v, want %+v", name, n.CustomErrors[0], want)
		}
		if want := (CustomMessage{Text: []Part{{Text: "Describe it"}}, Field: "Description"}); !reflect.DeepEqual(n.CustomErrors[1], want) {
			t.Errorf("%s: field message %+v, want %+v", name, n.CustomErrors[1], want)
		}
		if g.Fields["$Record.Name"].Name != "Name" {
			t.Errorf("%s: fields %+v", name, g.Fields)
		}
		if _, r := Compile(snap, build("Create", toStop, customErrorXML(strings.Repeat("x", 255)))); !r.Supported {
			t.Errorf("%s: 255 characters: %+v", name, r)
		}
	}
}

func TestCustomErrorRefusals(t *testing.T) {
	snap := beforeCatalog(t)
	snap.Objects[0].Fields = append(slices.Clone(snap.Objects[0].Fields), metadata.Field{Name: "BillingAddress", Options: metadata.Options{Components: []string{"BillingStreet", "BillingCity"}}})
	registerForTest(t, "customErrors")
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	msg := func(text, rest string) string {
		return "<customErrorMessages><errorMessage>" + text + "</errorMessage>" + rest + "</customErrorMessages>"
	}
	field := func(name string) string {
		return msg("m", "<fieldSelection>"+name+"</fieldSelection><isFieldError>true</isFieldError>")
	}
	valid := msg("No", "")
	for _, tc := range []struct{ body, code, message string }{
		{"", CodeInvalidReference, "The Custom Error element X has no error message."},
		{msg(" ", ""), CodeInvalidReference, "The Custom Error element X has no error message."},
		{valid + msg(" ", "<fieldSelection>Description</fieldSelection><isFieldError>true</isFieldError>"), CodeInvalidReference, "The Custom Error element X has no error message."},
		{valid + "<customErrorMessages><isFieldError>maybe</isFieldError></customErrorMessages>", CodeInvalidReference, "The Custom Error element X has no error message."},
		{msg("m", "<isFieldError>true</isFieldError>"), CodeInvalidReference, "Invalid flow reference: fieldSelection"},
		{field("Missing"), CodeInvalidReference, "Invalid flow reference: Missing"},
		{msg("m", "<isFieldError>maybe</isFieldError>"), CodeUnsupportedOption, "maybe isn't supported in flows yet"},
		{valid + "<faultConnector><targetReference>Gone</targetReference></faultConnector>", CodeUnsupportedOption, "faultConnector isn't supported in flows yet"},
		{msg("Hi {!Nope}", ""), CodeInvalidReference, "Invalid flow reference: Nope"},
		{valid + "<connector><targetReference>Gone</targetReference></connector>", CodeInvalidReference, "Invalid flow reference: Gone"},
		{msg("One", "") + msg("Two", "<isFieldError>false</isFieldError>"), CodeUnsupportedOption, "The Custom Error element X has more than one window message."},
		{field("description") + field("Description"), CodeUnsupportedOption, "The Custom Error element X has more than one message on Description."},
		{field("billingaddress"), CodeUnsupportedOption, "The Custom Error element X can't show a message on the compound field BillingAddress."},
		{msg(strings.Repeat("x", 256), ""), CodeUnsupportedOption, "The Custom Error element X has a message longer than 255 characters."},
	} {
		want := Reason{"customErrors", "X", tc.code, tc.message}
		for name, build := range map[string]func(string, string, string) []byte{"before": beforeXML, "after": afterXML} {
			_, r := Compile(snap, build("Create", "", "<customErrors><name>X</name>"+tc.body+"</customErrors>"))
			if len(r.Reasons) != 1 || r.Reasons[0] != want {
				t.Errorf("%s %q: %+v, want %+v", name, tc.message, r.Reasons, want)
			}
		}
	}
}

func TestCustomErrorRefusedElsewhere(t *testing.T) {
	snap := beforeCatalog(t)
	registerForTest(t, "customErrors")
	const element = "<customErrors><name>X</name><customErrorMessages><errorMessage>No</errorMessage></customErrorMessages></customErrors>"
	const toX = "<connector><targetReference>X</targetReference></connector>"
	const schedule = "<schedule><frequency>Daily</frequency><startDate>2026-12-18</startDate><startTime>12:00:00.000Z</startTime></schedule>"
	place := Reason{"customErrors", "X", CodeRuntimeMissing, msgCustomErrorPlace}
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerTypeForTest(t, "Flow", "")
	registerTypeForTest(t, "AutoLaunchedFlow", "Scheduled")
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordBeforeDelete")
	path := Reason{"customErrors", "X", CodeUnsupportedOption, "Custom Error isn't supported on scheduled paths."}
	for _, tc := range []struct {
		name, xml string
		want      Reason
	}{
		{"autolaunched", "<Flow><processType>AutoLaunchedFlow</processType><start>" + toX + "</start>" + element + "</Flow>", place},
		{"screen", "<Flow><processType>Flow</processType><start>" + toX + "</start>" + element + "</Flow>", place},
		{"scheduled", "<Flow><processType>AutoLaunchedFlow</processType><start><triggerType>Scheduled</triggerType><object>Account</object>" + schedule + toX + "</start>" + element + "</Flow>", place},
		{"before delete", "<Flow><processType>AutoLaunchedFlow</processType><start><triggerType>RecordBeforeDelete</triggerType><recordTriggerType>Delete</recordTriggerType><object>Account</object>" + toX + "</start>" + element + "</Flow>", place},
		{"scheduled path", string(afterXML("Create", "<scheduledPaths>"+toX+"<pathType>AsyncAfterCommit</pathType></scheduledPaths>", element)), path},
	} {
		_, r := Compile(snap, []byte(tc.xml))
		if !slices.Contains(r.Reasons, tc.want) {
			t.Errorf("%s: %+v, want %+v", tc.name, r.Reasons, tc.want)
		}
	}
}

// TestCustomErrorRefusedInProcess: Process Builder has no Custom Error action,
// so a process that holds the element is refused although it runs on a save.
func TestCustomErrorRefusedInProcess(t *testing.T) {
	snap := processCatalog(t)
	registerForTest(t, "customErrors")
	const element = "<customErrors><name>X</name><customErrorMessages><errorMessage>No</errorMessage></customErrorMessages></customErrors>"
	want := Reason{"customErrors", "X", CodeUnsupportedOption, "customErrors isn't supported in flows yet"}
	for name, file := range map[string]string{
		"record change": pbFile("onAllChanges", "now", "before", pbStart, pbFirst+element, false),
		"invocable":     strings.Replace(pbFile("onAllChanges", "now", "before", pbStart, pbFirst+element, false), "<processType>Workflow<", "<processType>InvocableProcess<", 1),
	} {
		_, r := Compile(snap, []byte(file))
		if !slices.Contains(r.Reasons, want) {
			t.Errorf("%s: %+v, want %+v", name, r.Reasons, want)
		}
	}
}

// TestCustomErrorPriorOnScheduledPath: a message that reads prior values on a
// scheduled path gives a second reason, which names the element's kind.
func TestCustomErrorPriorOnScheduledPath(t *testing.T) {
	snap := beforeCatalog(t)
	registerForTest(t, "customErrors")
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	path := "<scheduledPaths><connector><targetReference>X</targetReference></connector><pathType>AsyncAfterCommit</pathType></scheduledPaths>"
	element := "<customErrors><name>X</name><customErrorMessages><errorMessage>Was {!$Record__Prior.Name}</errorMessage></customErrorMessages></customErrors>"
	_, r := Compile(snap, []byte(afterXML("CreateAndUpdate", path, element)))
	for _, want := range []Reason{
		{"customErrors", "X", CodeUnsupportedOption, msgCustomErrorScheduled},
		{"customErrors", "X", CodeInvalidReference, `X (Custom Error) - Only flow paths that run immediately can reference the prior values of the triggering record. Remove the $Record__Prior reference from the "X" Custom Error element.`},
	} {
		if !slices.Contains(r.Reasons, want) {
			t.Errorf("%+v, want %+v", r.Reasons, want)
		}
	}
}
