package schedule

import (
	"fmt"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/records"
)

// TestProcessItemCustomError: a scheduled action whose save meets a Custom
// Error keeps none of its writes, and the item is tried again later.
func TestProcessItemCustomError(t *testing.T) {
	first := "<recordCreates><name>Later</name>" + connect("Blocked") + "<inputAssignments><field>Subject</field><value><stringValue>before the error</stringValue></value></inputAssignments><object>Task</object></recordCreates>"
	second := "<recordCreates><name>Blocked</name><inputAssignments><field>Name</field><value><stringValue>blocked</stringValue></value></inputAssignments><object>Account</object></recordCreates>"
	f := processProbe(t, processFlow(false, first+second, "One"))
	gate := "<Flow><label>Gate</label><processType>AutoLaunchedFlow</processType><start><object>Account</object><triggerType>RecordBeforeSave</triggerType><recordTriggerType>Create</recordTriggerType>" + connect("Stop") + "</start>" +
		"<customErrors><name>Stop</name><customErrorMessages><errorMessage>No {!$Record.Name} accounts</errorMessage></customErrorMessages></customErrors></Flow>"
	f.use(func(tx *records.Tx) error {
		_, a := tx.Automation(t.Context())
		n, _, err := flow.AddVersion(t.Context(), a.FlowTx(), "Gate", []byte(gate), f.user)
		if err != nil {
			return err
		}
		r, err := flow.Activate(t.Context(), a.FlowTx(), "Gate", n)
		if err == nil && !r.Supported {
			return fmt.Errorf("%v", r)
		}
		return err
	})
	f.contact("due", "2040-01-01")
	f.turn(true)
	f.items(1, "state='pending' AND attempts=1 AND due_at=$2 AND strpos(last_error,'FIELD_CUSTOM_VALIDATION_EXCEPTION: No blocked accounts')>0", f.now.Add(15*time.Minute))
	f.tasks(0, "")
	f.total("Account", 0)
}
