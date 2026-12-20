package interviews

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"salescompel/internal/contract"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
)

const accountChoiceSet = `<dynamicChoiceSets><name>Accts</name><dataType>String</dataType>
<displayField>Name</displayField><filterLogic>and</filterLogic>
<filters><field>Id</field><operator>EqualTo</operator><value><stringValue>{!recordId}</stringValue></value></filters>
<limit>3</limit><object>Account</object><valueField>Id</valueField></dynamicChoiceSets>`

const accountChoiceField = `<fields><name>RecPick</name><choiceReferences>Accts</choiceReferences>
<dataType>String</dataType><fieldText>Account</fieldText><fieldType>DropdownBox</fieldType></fields>`

func (f *fixture) screenFailed(r Run, screen, code string, rows int) {
	f.t.Helper()
	if r.Status != "failed" || r.Screen != nil {
		f.t.Fatalf("expected failed run, got %+v", r)
	}
	f.accounts(0)
	f.count("sc_flow.interviews", rows)
	f.failures(1)
	var source, element, kind, loggedCode string
	check(f.t, f.root.QueryRow(f.ctx, "SELECT source,element,element_kind,code FROM sc_flow.interview_failures WHERE tenant_id=$1", f.c.Tenant).Scan(&source, &element, &kind, &loggedCode))
	if source != "screen" || element != screen || kind != "screens" || loggedCode != code {
		f.t.Fatal(source, element, kind, loggedCode)
	}
}

func TestScreenChoiceQueryFailure(t *testing.T) {
	for _, op := range []string{"Start", "Next", "Get", "ReadAnswers", "Previous"} {
		t.Run(op, func(t *testing.T) {
			f := setup(t)
			xml := f.xml
			if op == "Start" {
				xml = f.startAtCreate()
			}
			field, screen := "Echo", "S2"
			lateAccess := op == "Get" || op == "ReadAnswers" || op == "Previous"
			if lateAccess {
				// With no access to Account the set is empty on S1. Once access
				// is granted the same saved input is bound to the Id filter.
				f.perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true}})
				field, screen = "Intro", "S1"
				xml = strings.Replace(xml, "<targetReference>Make</targetReference>", "<targetReference>S2</targetReference>", 1)
			}
			xml = strings.Replace(xml, "<interviewLabel>", accountChoiceSet+"<interviewLabel>", 1)
			marker := "<fields><name>" + field + "</name>"
			f.deploy(strings.Replace(xml, marker, accountChoiceField+marker, 1))
			begin := func(q request) (Run, error) {
				return Start(q.ctx, q.rtx, q.tx, q.c, "Probe", "one", map[string]json.RawMessage{"recordId": []byte(`"not-an-id"`)})
			}
			r := f.do(begin)
			if op == "Start" {
				f.screenFailed(r, screen, "INVALID_QUERY_FILTER_OPERATOR", 1)
				again := f.do(begin)
				if again.Status != "failed" || again.ID != r.ID {
					t.Fatal(again)
				}
				f.failures(1)
				return
			}
			if op == "Previous" {
				r = f.do(next(r))
			}
			if lateAccess {
				f.perms = policytest.Admin()
			}
			switch op {
			case "Get":
				r = f.do(get(r))
			case "Previous":
				r = f.do(previous(r))
			default:
				r = f.do(next(r))
			}
			f.screenFailed(r, screen, "INVALID_QUERY_FILTER_OPERATOR", 0)
		})
	}
}

func TestScreenRecordTextFailure(t *testing.T) {
	for _, op := range []string{"display", "paused"} {
		t.Run(op, func(t *testing.T) {
			f := setup(t)
			xml := strings.Replace(f.xml, "</Flow>", "<variables><name>Acct</name><dataType>SObject</dataType><objectType>Account</objectType></variables></Flow>", 1)
			if op == "display" {
				f.deploy(strings.Replace(xml, "Made {!Make}", "Made {!Acct}", 1))
				f.screenFailed(f.do(next(f.do(start("one")))), "S2", "UNKNOWN_EXCEPTION", 0)
			} else {
				f.deploy(strings.Replace(xml, "P72 paused text", "{!Acct}", 1))
				f.screenFailed(f.do(pause(f.do(start("one")))), "S1", "UNKNOWN_EXCEPTION", 0)
			}
		})
	}
}

func TestScreenResumedReason(t *testing.T) {
	f := setup(t)
	first := f.do(resume(f.do(pause(f.do(start("one"))))))
	second := f.do(next(first))
	f.do(previous(second))
	f.c.Now = f.c.Now.Add(25 * time.Hour)
	f.do(func(q request) (Run, error) { return Run{}, Prune(q.ctx, q.tx, q.c.Tenant, q.c.Now) })
	if list := f.paused(); len(list) != 1 || list[0].ID != first.ID || list[0].Reason != "draft" {
		t.Fatalf("pruned run: %+v", list)
	}
}

func TestScreenNUL(t *testing.T) {
	t.Run("requestId", func(t *testing.T) {
		f := setup(t)
		_, err := f.request(start("a\x00b"))
		invalid(t, err)
		f.count("sc_flow.interviews", 0)
	})
	t.Run("reason", func(t *testing.T) {
		f := setup(t)
		r := f.do(start("one"))
		_, err := f.request(func(q request) (Run, error) {
			return Pause(q.ctx, q.rtx, q.tx, q.c, r.ID, r.Revision, nil, "a\x00b")
		})
		invalid(t, err)
		if f.revision(r) != r.Revision {
			t.Fatal("revision changed")
		}
	})
	t.Run("answer", func(t *testing.T) {
		f := setup(t)
		r := f.do(start("one"))
		result, err := f.request(func(q request) (Run, error) {
			return Next(q.ctx, q.rtx, q.tx, q.c, r.ID, r.Revision, map[string]json.RawMessage{"Txt": []byte(`"a\u0000b"`), "Check": []byte("false")})
		})
		var bad *AnswerError
		if !errors.As(err, &bad) || len(bad.Fields) != 1 || bad.Fields[0].Field != "Txt" || bad.Fields[0].Code != "BAD_VALUE" {
			t.Fatalf("want BAD_VALUE on Txt, got run %q, error %v", result.Status, err)
		}
		f.accounts(0)
		f.failures(0)
		if f.revision(r) != r.Revision {
			t.Fatal("revision changed")
		}
	})
	t.Run("formula input", func(t *testing.T) {
		f := setup(t)
		xml := strings.Replace(f.xml, "<interviewLabel>", `<formulas><name>EchoId</name><dataType>String</dataType><expression>{!recordId}</expression></formulas><interviewLabel>`, 1)
		f.deploy(strings.Replace(xml, "Record: {!recordId}", "Record: {!EchoId}", 1))
		begin := func(raw string) action {
			return func(q request) (Run, error) {
				return Start(q.ctx, q.rtx, q.tx, q.c, "Probe", "one", map[string]json.RawMessage{"recordId": []byte(raw)})
			}
		}
		_, err := f.request(begin(`"a\u0000b"`))
		var bad *contract.APIError
		if !errors.As(err, &bad) || bad.Code != "BAD_VALUE" {
			t.Fatalf("want BAD_VALUE, got %v", err)
		}
		f.count("sc_flow.interviews", 0)
		f.failures(0)
		if r := f.do(begin(`"a\\u0000b"`)); r.Status != "running" {
			t.Fatal(r)
		}
	})
}
