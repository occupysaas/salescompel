package platform

import (
	"context"
	"fmt"
	"salescompel/internal/records"
	"slices"
	"strings"
	"testing"
)

func TestOrderEveryPath(t *testing.T) {
	f := newWriteFixture(t)
	var got, slots []records.Stage
	t.Cleanup(records.ObserveStagesForTest(func(st records.Stage, obj string) {
		if obj == "Account" {
			got = append(got, st)
		}
	}))
	slotStages := []records.Stage{records.StageBeforeSaveFlows, records.StageBeforeTriggers, records.StageDuplicateRules, records.StageAfterTriggers, records.StageAssignmentRules, records.StageAutoResponseRules, records.StageWorkflowRules, records.StageEscalationRules, records.StageProcesses, records.StageAfterSaveFlows, records.StageEntitlementRules, records.StagePostCommit, records.StageBeforeDeleteFlows, records.StageAfterDeleteFlows, records.StageAfterUndeleteFlows}
	for _, st := range slotStages {
		records.RegisterSlot(st, "Account", func(context.Context, *records.Automation, records.SlotRow) error {
			slots = append(slots, st)
			return nil
		})
	}
	for _, path := range []string{"rest", "composite-false", "composite-true", "collections-false", "collections-true", "graph", "batch", "tree"} {
		t.Run(path, func(t *testing.T) {
			id := f.created("Account", `{"Name":"target"}`)
			for _, op := range []string{"create", "update", "upsert", "delete", "undelete"} {
				if path == "tree" && op != "create" || op == "undelete" && path != "rest" {
					continue
				}
				method, url, data := "POST", "sobjects/Account", map[string]any{"Name": "order"}
				stages := records.SaveStages
				switch op {
				case "update":
					method, url = "PATCH", url+"/"+id
				case "upsert":
					method, url = "PATCH", url+"/Compat_Key__c/order-"+path
				case "delete":
					method, url, data = "DELETE", url+"/"+id, nil
					stages = records.DeleteStages
				case "undelete":
					url, data = "candidate/recyclebin/undelete", map[string]any{"ids": []string{id}}
					stages = records.UndeleteStages
				}
				outer := strings.HasSuffix(path, "true")
				sub := map[string]any{"method": method, "url": "/services/data/v65.0/" + url, "referenceId": "row"}
				if data != nil {
					sub["body"] = data
				}
				var body any
				if data != nil {
					body = data
				}
				switch {
				case path == "tree":
					url = "composite/tree/Account"
					data["attributes"] = map[string]string{"type": "Account", "referenceId": "row"}
					body = map[string]any{"records": []any{data}}
				case strings.HasPrefix(path, "composite-"):
					method, url = "POST", "composite"
					body = map[string]any{"allOrNone": outer, "compositeRequest": []any{sub}}
				case path == "graph":
					method, url = "POST", "composite/graph"
					body = map[string]any{"graphs": []any{map[string]any{"graphId": "g", "compositeRequest": []any{sub}}}}
				case path == "batch":
					node := map[string]any{"method": method, "url": "v65.0/" + url}
					if data != nil {
						node["richInput"] = data
					}
					method, url = "POST", "composite/batch"
					body = map[string]any{"batchRequests": []any{node}}
				case strings.HasPrefix(path, "collections-"):
					url = "composite/sobjects"
					if data == nil {
						url += fmt.Sprintf("?ids=%s&allOrNone=%t", id, outer)
					} else {
						data["attributes"] = map[string]string{"type": "Account"}
						if op == "update" {
							data["Id"] = id
						}
						if op == "upsert" {
							url += "/Account/Compat_Key__c"
							data["Compat_Key__c"] = "order-" + path
						}
						body = map[string]any{"allOrNone": outer, "records": []any{data}}
					}
				}
				raw := ""
				if body != nil {
					raw = probeJSON(t, body)
				}
				got, slots = nil, nil
				code, out := f.do(method, url, raw, false)
				var want []records.Stage
				for _, st := range stages {
					if slices.Contains(slotStages, st) {
						want = append(want, st)
					}
				}
				if code >= 300 || !slices.Equal(got, stages) || !slices.Equal(slots, want) {
					t.Fatalf("%s: %d %v stages %v slots %v", op, code, out, got, slots)
				}
			}
		})
	}
}
