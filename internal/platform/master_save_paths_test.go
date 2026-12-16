package platform

import (
	"context"
	"fmt"
	"salescompel/internal/records"
	"salescompel/internal/validation"
	"strings"
	"testing"
)

func masterRuleHTTP(t *testing.T) rollupHTTP {
	f := newRollupHTTP(t)
	ruleObservation{Object: "Rm__c", Rules: []validation.Rule{{Name: "Limit", Active: true, Formula: "Total__c > 100", Message: "total exceeded", DisplayField: "Total__c"}}}.install(t, f.readFixture)
	return f
}

func TestRESTMasterFailure(t *testing.T) {
	f := masterRuleHTTP(t)
	m := f.master("A")
	code, body := f.do("POST", "sobjects/Rd__c", detailJSON(m, "150", "Won"), false)
	wantFailure(t, "master rule", code, body, 400, "FIELD_CUSTOM_VALIDATION_EXCEPTION")
	err := body.([]any)[0].(map[string]any)
	if err["message"] != "total exceeded" || fmt.Sprint(err["fields"]) != "[Total__c]" {
		t.Fatal(body)
	}
	f.want("rollback", m, "0", "0")
}

func TestCollectionsPartialMasterFailureRetries(t *testing.T) {
	for _, same := range []bool{false, true} {
		t.Run(fmt.Sprintf("same=%t", same), func(t *testing.T) {
			f := masterRuleHTTP(t)
			a, b := f.master("A"), f.master("B")
			middle := b
			if same {
				middle = a
			}
			calls := 0
			t.Cleanup(records.ObserveStagesForTest(nil))
			records.RegisterSlot(records.StageBeforeTriggers, "Rd__c", func(context.Context, *records.Automation, records.SlotRow) error { calls++; return nil })
			rows := []string{}
			for i, m := range []string{a, middle, a} {
				rows = append(rows, `{"attributes":{"type":"Rd__c"},`+detailJSON(m, []string{"30", "150", "40"}[i], "Won")[1:])
			}
			code, body := f.do("POST", "composite/sobjects", `{"allOrNone":false,"records":[`+strings.Join(rows, ",")+"]}", false)
			list, ok := body.([]any)
			if code != 200 || !ok || len(list) != 3 {
				t.Fatal(code, body)
			}
			for i, raw := range list {
				item := raw.(map[string]any)
				if !same && i != 1 {
					if item["success"] != true {
						t.Fatal(item)
					}
					continue
				}
				if itemCode(item) != "FIELD_CUSTOM_VALIDATION_EXCEPTION" || item["errors"].([]any)[0].(map[string]any)["message"] != "total exceeded" {
					t.Fatal(item)
				}
			}
			if same {
				f.want("same master", a, "0", "0")
			} else {
				f.want("retried", a, "70", "2")
				if calls != 5 {
					t.Fatal("detail attempts", calls)
				}
			}
			f.want("failed", b, "0", "0")
		})
	}
}

func TestLimitFailsWholeUnit(t *testing.T) {
	c := newColl(t)
	t.Cleanup(records.ObserveStagesForTest(nil))
	n := 0
	const msg = "Too many SOQL queries: 101"
	records.RegisterSlot(records.StageBeforeTriggers, "Account", func(context.Context, *records.Automation, records.SlotRow) error {
		n++
		if n == 3 {
			return &records.LimitError{Message: msg}
		}
		return nil
	})
	row := `{"attributes":{"type":"Account"},"Name":"limit test"}`
	list := c.items(c.call("POST", "composite/sobjects", `{"records":[`+row+","+row+","+row+"]}"))
	if len(list) != 3 || n != 3 {
		t.Fatal(list, n)
	}
	for _, item := range list {
		if itemCode(item) != "LIMIT_EXCEEDED" || item["errors"].([]any)[0].(map[string]any)["message"] != msg {
			t.Fatal(item)
		}
	}
	if c.named(c.a, "limit test") != 0 {
		t.Fatal("limit committed rows")
	}
}

func TestMasterFailureBoundaries(t *testing.T) {
	for _, path := range []string{"composite", "graph", "batch", "tree"} {
		t.Run(path, func(t *testing.T) {
			f := masterRuleHTTP(t)
			a, b := f.master("A"), f.master("B")
			rows := []string{detailJSON(a, "30", "Won"), detailJSON(b, "150", "Won")}
			var subs []string
			for i, row := range rows {
				subs = append(subs, fmt.Sprintf(`{"method":"POST","url":"/services/data/v65.0/sobjects/Rd__c","referenceId":"r%d","body":%s}`, i, row))
			}
			url, body := "composite", `{"allOrNone":false,"compositeRequest":[`+strings.Join(subs, ",")+"]}"
			switch path {
			case "graph":
				url = "composite/graph"
				body = fmt.Sprintf(`{"graphs":[{"graphId":"bad","compositeRequest":[%s]},{"graphId":"good","compositeRequest":[%s]}]}`, subs[1], subs[0])
			case "batch":
				url = "composite/batch"
				body = batchJSON(batchItem("POST", "v65.0/sobjects/Rd__c", rows[1]), batchItem("POST", "v65.0/sobjects/Rd__c", rows[0]))
			case "tree":
				url = "composite/tree/Rd__c"
				body = `{"records":[{"attributes":{"type":"Rd__c","referenceId":"bad"},` + rows[1][1:] + "]}"
			}
			code, out := f.do("POST", url, body, false)
			if path == "tree" {
				if code != 400 {
					t.Fatal(code, out)
				}
			} else if code != 200 {
				t.Fatal(code, out)
			}
			if !strings.Contains(fmt.Sprint(out), "FIELD_CUSTOM_VALIDATION_EXCEPTION") || !strings.Contains(fmt.Sprint(out), "total exceeded") {
				t.Fatal(out)
			}
			if path != "tree" {
				f.want("survivor", a, "30", "1")
			}
			f.want("rejected", b, "0", "0")
		})
	}
}

func TestUndeleteMasterFailurePerID(t *testing.T) {
	f := newRollupHTTP(t)
	a, b := f.master("A"), f.master("B")
	good := f.created("Rd__c", detailJSON(a, "30", "Won"))
	bad := f.created("Rd__c", detailJSON(b, "150", "Won"))
	for _, id := range []string{good, bad} {
		if code, out := f.do("DELETE", "sobjects/Rd__c/"+id, "", false); code != 204 {
			t.Fatal(code, out)
		}
	}
	ruleObservation{Object: "Rm__c", Rules: []validation.Rule{{Name: "Limit", Active: true, Formula: "Total__c > 100", Message: "total exceeded"}}}.install(t, f.readFixture)
	code, body := f.do("POST", "candidate/recyclebin/undelete", probeJSON(t, map[string]any{"ids": []string{good, bad}}), false)
	if code != 200 {
		t.Fatal(code, body)
	}
	list := body.(map[string]any)["results"].([]any)
	if list[0].(map[string]any)["success"] != true || itemCode(list[1].(map[string]any)) != "FIELD_CUSTOM_VALIDATION_EXCEPTION" {
		t.Fatal(body)
	}
	f.want("restored", a, "30", "1")
	f.want("still deleted", b, "0", "0")
}

func TestRESTLimitError(t *testing.T) {
	c := newColl(t)
	t.Cleanup(records.ObserveStagesForTest(nil))
	const msg = "Too many SOQL queries: 101"
	records.RegisterSlot(records.StageBeforeTriggers, "Account", func(context.Context, *records.Automation, records.SlotRow) error {
		return fmt.Errorf("before trigger: %w", &records.LimitError{Message: msg})
	})
	code, body := c.call("POST", "sobjects/Account", `{"Name":"limit test"}`)
	wantFailure(t, "REST limit", code, body, 400, "LIMIT_EXCEEDED")
	if body.([]any)[0].(map[string]any)["message"] != msg {
		t.Fatal(body)
	}
}

func TestLimitErrorWire(t *testing.T) {
	c := newColl(t)
	t.Cleanup(records.ObserveStagesForTest(nil))
	const msg = "Too many SOQL queries: 101"
	records.RegisterSlot(records.StageBeforeTriggers, "Account", func(ctx context.Context, a *records.Automation, _ records.SlotRow) error {
		for range 101 {
			if _, err := a.Query(ctx, records.ModeUser, "SELECT Id FROM Account LIMIT 1"); err != nil {
				return err
			}
		}
		return nil
	})
	code, body := c.call("POST", "sobjects/Account", `{"Name":"limit test"}`)
	wantFailure(t, "REST limit", code, body, 400, "LIMIT_EXCEEDED")
	item := body.([]any)[0].(map[string]any)
	fields, ok := item["fields"].([]any)
	if item["message"] != msg || !ok || len(fields) != 0 {
		t.Fatal(body)
	}
}

func TestGraphUnitsIndependent(t *testing.T) {
	f := newRollupHTTP(t)
	t.Cleanup(records.ObserveStagesForTest(nil))
	calls := 0
	records.RegisterSlot(records.StageAfterSaveFlows, "Rm__c", func(ctx context.Context, a *records.Automation, row records.SlotRow) error {
		for range 100 {
			_, err := a.Query(ctx, records.ModeUser, "SELECT Id FROM Rm__c LIMIT 1")
			if err != nil {
				return err
			}
			calls++
		}
		return nil
	})
	sub := `{"method":"POST","url":"/services/data/v65.0/sobjects/Rm__c","referenceId":"r","body":{"Name":"A"}}`
	code, out := f.do("POST", "composite/graph", fmt.Sprintf(`{"graphs":[{"graphId":"one","compositeRequest":[%s]},{"graphId":"two","compositeRequest":[%s]}]}`, sub, sub), false)
	if code != 200 || calls != 200 {
		t.Fatal(code, calls, out)
	}
	for _, g := range out.(map[string]any)["graphs"].([]any) {
		if g.(map[string]any)["isSuccessful"] != true {
			t.Fatal(g)
		}
	}
}
