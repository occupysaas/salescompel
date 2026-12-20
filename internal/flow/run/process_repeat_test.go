package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/records"
	"salescompel/internal/soql"
)

func incrementEmployees(step string) string {
	return `<formulas><name>Increment</name><dataType>Number</dataType><expression>{!current.NumberOfEmployees} + 1</expression></formulas>` +
		processUpdate(step, "NumberOfEmployees", "<elementReference>Increment</elementReference>", "")
}

func employeeCount(t *testing.T, f *recordFixture) string {
	t.Helper()
	res, err := f.tx.Query(t.Context(), "SELECT NumberOfEmployees FROM Account", soql.Options{})
	check(t, err)
	if len(res.Records) != 1 {
		t.Fatal(res.Records)
	}
	return fmt.Sprint(res.Records[0]["NumberOfEmployees"])
}

func TestProcessRepeats(t *testing.T) {
	for _, tc := range []struct {
		repeat bool
		want   string
	}{{false, "1"}, {true, "6"}} {
		t.Run(fmt.Sprint(tc.repeat), func(t *testing.T) {
			f := afterProbe(t)
			activateBefore(t, f, "Increment", processXML("Account", "onAllChanges", incrementEmployees("Step"), tc.repeat))
			_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "initial", "NumberOfEmployees": json.Number("0")})
			check(t, err)
			if got := employeeCount(t, f); got != tc.want {
				t.Fatalf("employees = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestProcessRepeatUncounted(t *testing.T) {
	for _, tc := range []struct {
		repeat bool
		want   string
	}{{false, "0"}, {true, "6"}} {
		t.Run(fmt.Sprint(tc.repeat), func(t *testing.T) {
			f := afterProbe(t)
			cond := processCondition("current.Name", "EqualTo", "<stringValue>ready</stringValue>")
			activateBefore(t, f, "CheckFirst", processXML("Account", "onAllChanges", processDecision(cond, "Save")+incrementEmployees("Save"), tc.repeat))
			activateBefore(t, f, "EnableLater", processXML("Account", "onCreateOnly", processUpdate("Step", "Name", "<stringValue>ready</stringValue>", ""), false))
			_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "initial", "NumberOfEmployees": json.Number("0")})
			check(t, err)
			f.names(map[string]int{"ready": 1})
			if got := employeeCount(t, f); got != tc.want {
				t.Fatalf("employees = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestProcessNotRepeatedByFlow(t *testing.T) {
	f := afterProbe(t)
	for _, repeat := range []bool{false, true} {
		name := fmt.Sprintf("Repeat%t", repeat)
		activateBefore(t, f, name, processXML("Account", "onAllChanges", createTask("Step", name, ""), repeat))
	}
	installAfter(t, f, "Touch", "Account", "CreateAndUpdate", "", "", selfUpdate("changed by flow"))
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "initial"})
	check(t, err)
	f.names(map[string]int{"changed by flow": 1})
	wantTasks(t, f, "Repeatfalse", "Repeattrue", "Self")
}

func TestProcessesDepthLimit(t *testing.T) {
	f := afterProbe(t)
	for _, tc := range []struct{ name, from, to string }{{"Ping", "A", "B"}, {"Pong", "B", "A"}} {
		match := processCondition("current.Name", "EqualTo", "<stringValue>"+tc.from+"</stringValue>")
		body := processDecision(match, "Log") + createTask("Log", tc.name, "Save") + processUpdate("Save", "Name", "<stringValue>"+tc.to+"</stringValue>", "")
		activateBefore(t, f, tc.name, processXML("Account", "onAllChanges", body, true))
	}
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "A"})
	if err != nil {
		var limit *records.LimitError
		if !errors.As(err, &limit) || !strings.Contains(limit.Message, "maximum trigger depth exceeded") {
			t.Fatal(err)
		}
		return
	}
	wantTasks(t, f, "Ping", "Ping", "Ping", "Ping", "Ping", "Ping", "Pong", "Pong", "Pong", "Pong", "Pong", "Pong")
}

// New records get their own run count, so only the save depth stops this chain.
func TestProcessSaveDepthError(t *testing.T) {
	f := afterProbe(t)
	body := `<recordCreates><name>Step</name><object>Account</object><inputAssignments><field>Name</field><value><stringValue>child</stringValue></value></inputAssignments></recordCreates>`
	activateBefore(t, f, "NextAccount", processXML("Account", "onCreateOnly", body, false))
	outer := processXML("Contact", "onCreateOnly", body, false)
	activateBefore(t, f, "FirstAccount", strings.Replace(outer, "P74 Act", "First process", 1))
	_, err := f.tx.Create(t.Context(), "Contact", map[string]any{"LastName": "parent"})
	var limit *records.LimitError
	if !errors.As(err, &limit) || limit.Message != flowPrefix("First process")+"maximum trigger depth exceeded" {
		t.Fatalf("save error = %#v", err)
	}
}
