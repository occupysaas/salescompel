package schedule

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"salescompel/internal/records"
)

func TestClaimedProcessItemRemovedBeforeRestore(t *testing.T) {
	for _, root := range []string{"Contact", "Account"} {
		t.Run(root, func(t *testing.T) {
			f := processProbe(t, processFlow(false, logRecord, "One"))
			contact := f.contact("old action", "2040-01-01")
			id := contact
			if root == "Account" {
				f.save(func(tx *records.Tx) error {
					var err error
					id, err = tx.Create(t.Context(), "Account", map[string]any{"Name": "parent"})
					if err != nil {
						return err
					}
					return tx.Update(t.Context(), "Contact", contact, map[string]any{"AccountId": id})
				})
			}
			groups := f.claimed("w")
			f.save(func(tx *records.Tx) error { return tx.Delete(t.Context(), root, id) })
			f.save(func(tx *records.Tx) error {
				res, err := tx.Undelete(t.Context(), []string{id})
				if err == nil && !res[0].Success {
					return fmt.Errorf("restore failed: %+v", res[0])
				}
				return err
			})
			f.runGroups("w", groups)
			f.total("Task WHERE Subject='old action'", 0)
			f.items(0, "true")
		})
	}
}

func TestProcessEventCannotRetimeOwnReplacementToNow(t *testing.T) {
	later := updateContact("Later", "LastName", "<stringValue>left</stringValue>", "Date") +
		updateContact("Date", "Birthdate", "<dateValue>2040-01-02</dateValue>", "Again") +
		updateContact("Again", "LastName", "<stringValue>go again</stringValue>", "Retime") +
		updateContact("Retime", "Birthdate", "<dateValue>2039-12-31</dateValue>", "")
	f := processProbe(t, processFlow(true, later, "One"))
	f.contact("loop", "2040-01-01")
	f.turn(true)
	f.items(1, "state='pending' AND attempts=1 AND due_at=$2 AND last_error LIKE 'SELF_RESCHEDULING_ASYNC_PATH:%Process probe%'", f.now.Add(15*time.Minute))
	f.total("Contact WHERE LastName='go' AND Birthdate=2040-01-01", 1)
}

func TestProcessSelfRescheduleBypassesUpdateFaultConnector(t *testing.T) {
	recoverAction := strings.Replace(createLater("Task", "Subject", "<stringValue>caught</stringValue>"), "<name>Later</name>", "<name>Caught</name>", 1)
	again := strings.Replace(updateContact("Again", "LastName", "<stringValue>go again</stringValue>", ""), "</recordUpdates>", "<faultConnector><targetReference>Caught</targetReference></faultConnector></recordUpdates>", 1)
	later := updateContact("Later", "LastName", "<stringValue>left</stringValue>", "Again") + again + recoverAction
	f := processProbe(t, processFlow(true, later, "One"))
	f.contact("self", "2040-01-01")
	f.turn(true)
	f.tasks(0, "")
	f.items(1, "attempts=1 AND last_error LIKE 'SELF_RESCHEDULING_ASYNC_PATH:%Process probe%'")
	f.total("Contact WHERE LastName='go'", 1)
}
