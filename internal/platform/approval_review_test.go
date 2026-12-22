package platform

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/bulk"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

func reviewStep(name, user, extra string) string {
	return "<approvalStep><assignedApprover><approver><name>" + user + "</name><type>user</type></approver></assignedApprover><label>" + name + "</label><name>" + name + "</name>" + extra + "</approvalStep>"
}
func reviewProcess(steps string) string {
	return "<ApprovalProcess><active>true</active><allowRecall>true</allowRecall>" + steps + "<finalApprovalRecordLock>false</finalApprovalRecordLock><finalRejectionRecordLock>true</finalRejectionRecordLock><label>Review</label><recordEditability>AdminOrCurrentApprover</recordEditability></ApprovalProcess>"
}
func TestApprovalReview(t *testing.T) {
	for _, kind := range []string{"Lead", "Account", "Contact", "private", "advance", "formula", "entry", "back", "resubmit", "delete", "stale", "read", "serialize", "paths", "submitRace", "first", "itemFault", "ApproveRecord", "RejectRecord", "comments", "cycles", "bulkDelete"} {
		t.Run(kind, func(t *testing.T) {
			f := newWriteFixture(t)
			rep, boss := f.newUser("rev-rep", "Standard User"), f.newUser("rev-boss", "Standard User")
			obj := "Account"
			if kind == "Lead" || kind == "Contact" {
				obj = kind
			}
			if kind == "private" || kind == "advance" {
				setOWD(t, f, obj, "None")
			}
			user := usernameOf(f.readFixture, boss.user)
			steps := reviewStep("One", user, "")
			fault := "<entryCriteria><formula>1 / 0 = 1</formula></entryCriteria>"
			switch kind {
			case "ApproveRecord", "RejectRecord":
				steps = reviewStep("One", user, "<entryCriteria><formula>1 = 2</formula></entryCriteria><ifCriteriaNotMet>"+kind+"</ifCriteriaNotMet>")
			case "itemFault":
				f.formulaField("Account", map[string]any{"name": "Broken__c", "label": "Broken", "formula": "1 / (LEN(Name) - LEN(Name))", "returnType": "Number", "precision": 18, "scale": 2})
				steps = reviewStep("One", user, "<entryCriteria><criteriaItems><field>Account.Broken__c</field><operation>equals</operation><value>1</value></criteriaItems></entryCriteria><ifCriteriaNotMet>ApproveRecord</ifCriteriaNotMet>")
			case "cycles":
				back := "<rejectBehavior><type>BackToPrevious</type></rejectBehavior>"
				steps += reviewStep("Middle", usernameOf(f.readFixture, f.user), "<entryCriteria><criteriaItems><field>Account.Name</field><operation>equals</operation><value>Review</value></criteriaItems></entryCriteria><ifCriteriaNotMet>GotoNextStep</ifCriteriaNotMet>"+back) + reviewStep("Last", user, back)
			case "advance":
				steps = reviewStep("One", usernameOf(f.readFixture, f.user), "") + reviewStep("Two", user, "<rejectBehavior><type>RejectRequest</type></rejectBehavior>")
			case "formula":
				steps = reviewStep("One", user, fault+"<ifCriteriaNotMet>ApproveRecord</ifCriteriaNotMet>")
			case "entry":
				steps += fault
			case "back":
				steps += reviewStep("Skip", user, "<entryCriteria><formula>1 = 2</formula></entryCriteria><ifCriteriaNotMet>GotoNextStep</ifCriteriaNotMet><rejectBehavior><type>RejectRequest</type></rejectBehavior>") + reviewStep("Last", user, "<rejectBehavior><type>BackToPrevious</type></rejectBehavior>")
			case "first":
				steps = strings.Replace(steps, "</assignedApprover>", "<approver><name>"+usernameOf(f.readFixture, f.user)+"</name><type>user</type></approver><whenMultipleApprovers>FirstResponse</whenMultipleApprovers></assignedApprover>", 1)
			}
			installApproval(t, f.readFixture, obj+".Review", reviewProcess(steps), true)
			acct := rep.created("Account", `{"Name":"Review"}`)
			id := acct
			if obj == "Lead" {
				id = conversionLead(t, f, rep.user)
			}
			if obj == "Contact" {
				id = rep.created("Contact", `{"LastName":"Test","AccountId":"`+acct+`"}`)
			}
			action := func(as readFixture, op, id string) map[string]any {
				return approve(t, as, fmt.Sprintf(`{"actionType":"%s","contextId":"%s"}`, op, id))
			}
			if kind == "read" || kind == "serialize" {
				err := as(t, f, rep.user, func(s *Store, p Principal) error {
					if kind == "read" {
						p.Perms = policy.Union(policy.PermissionSet{})
					}
					_, err := s.recordTx(p).ProcessApproval(t.Context(), records.ApprovalRequest{ActionType: "Submit", ContextID: id}, time.Now())
					if kind == "read" {
						if err == nil {
							t.Error("submitted without Read")
						}
						return nil
					}
					if err != nil {
						return err
					}
					_, err = f.s.pool.Exec(t.Context(), "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE NOWAIT", f.tenant, id)
					var pg *pgconn.PgError
					if !errors.As(err, &pg) || pg.Code != "55P03" {
						t.Errorf("expected locked target: %v", err)
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if kind == "submitRace" {
				ch := make(chan any, 2)
				for range 2 {
					go func() {
						var b any
						defer func() { ch <- b }()
						_, b = rep.do("POST", "process/approvals", `{"requests":[{"actionType":"Submit","contextId":"`+id+`"}]}`, false)
					}()
				}
				got := fmt.Sprint(<-ch, <-ch)
				if strings.Count(got, "success:true") != 1 || !strings.Contains(got, "ALREADY_IN_PROCESS") {
					t.Fatal(got)
				}
				return
			}
			if kind == "comments" {
				for _, n := range []int{4001, 4000} {
					got := approve(t, rep, fmt.Sprintf(`{"actionType":"Submit","contextId":"%s","comments":"%s"}`, id, strings.Repeat("界", n)))
					if n == 4001 && approvalError(got) != "STRING_TOO_LONG" || n == 4000 && got["success"] != true {
						t.Fatalf("%d: %v", n, got)
					}
				}
				return
			}
			r := action(rep, "Submit", id)
			if kind == "ApproveRecord" || kind == "RejectRecord" {
				if r["instanceStatus"] != map[string]string{"ApproveRecord": "Approved", "RejectRecord": "Rejected"}[kind] {
					t.Fatal(r)
				}
				return
			}
			edit := func(as readFixture) {
				if c, b := as.do("PATCH", "sobjects/Account/"+acct, `{"Phone":"123"}`, false); c != 204 {
					t.Fatal(c, b)
				}
			}
			if kind == "private" || kind == "itemFault" || kind == "formula" || kind == "entry" {
				want := "FIELD_INTEGRITY_EXCEPTION"
				if kind == "private" {
					want = "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY"
				}
				if approvalError(r) != want {
					t.Errorf("expected %s: %v", want, r)
				}
				edit(rep)
				return
			}
			if r["success"] != true {
				t.Fatal(r)
			}
			item := workitem(r, 0)
			switch kind {
			case "Lead", "Account", "Contact":
				req := records.ConvertRequest{ConvertedStatus: "Qualified", LeadID: id}
				if obj != "Lead" {
					req.LeadID = conversionLead(t, f, rep.user)
					req.AccountID = acct
				}
				if obj == "Contact" {
					req.ContactID = id
				}
				_, err := convertAs(t, f, rep.user, req)
				var api *records.APIError
				if !errors.As(err, &api) || api.Code != "ENTITY_IS_LOCKED" {
					t.Fatal(err)
				}
			case "back":
				r = action(boss, "Approve", item)
				r = action(boss, "Reject", workitem(r, 0))
				if r["instanceStatus"] != "Pending" || fmt.Sprint(r["actorIds"]) != "["+boss.user+"]" {
					t.Fatal(r)
				}
			case "cycles":
				r = action(boss, "Approve", item)
				r = action(f.readFixture, "Approve", workitem(r, 0))
				r = action(boss, "Reject", workitem(r, 0))
				r = action(f.readFixture, "Reject", workitem(r, 0))
				if c, b := f.do("PATCH", "sobjects/Account/"+id, `{"Name":"Skip middle"}`, false); c != 204 {
					t.Fatal(c, b)
				}
				r = action(boss, "Approve", workitem(r, 0))
				r = action(boss, "Reject", workitem(r, 0))
				if fmt.Sprint(r["actorIds"]) != "["+boss.user+"]" {
					t.Fatal(r)
				}
			case "resubmit":
				edit(boss)
				if r = action(boss, "Reject", item); r["instanceStatus"] != "Rejected" {
					t.Fatal(r)
				}
				r = action(rep, "Submit", id)
				if r = action(boss, "Approve", workitem(r, 0)); r["instanceStatus"] != "Approved" {
					t.Fatal(r)
				}
				edit(rep)
			case "advance":
				if _, b := f.do("PATCH", "sobjects/ProcessInstanceWorkitem/"+item, `{"ActorId":"`+boss.user+`"}`, false); !strings.Contains(fmt.Sprint(b), "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY") {
					t.Fatal(b)
				}
				if got := action(f.readFixture, "Approve", item); approvalError(got) != "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY" {
					t.Fatal(got)
				}
				// The failed advance must leave the original item available for recall.
				if got := action(rep, "Removed", item); got["instanceStatus"] != "Removed" {
					t.Fatal(got)
				}
				edit(rep)
			case "paths":
				p := bulkAs(t, f, rep.user)
				j := bulkRun(t, f, p, bulk.JobSpec{Object: "Account", Operation: "update"}, "Id,Description\n"+id+",changed\n")
				if msg := bulkFile(t, f, p, j.ID, bulk.ResultFailed); !strings.Contains(msg, "ENTITY_IS_LOCKED") {
					t.Errorf("bulk: %s", msg)
				}
				err := as(t, f, rep.user, func(s *Store, p Principal) error {
					_, _, err := s.recordTx(p).UpsertBy(t.Context(), "Account", "Id", id, map[string]any{"Description": "changed"}, nil)
					return err
				})
				var api *records.APIError
				if !errors.As(err, &api) || api.Code != "ENTITY_IS_LOCKED" {
					t.Errorf("upsert: %v", err)
				}
				seedAction(t, f.readFixture, "ApprovalEdit", strings.Replace(actionXML, "<start/>", `<start><connector><targetReference>MarkAccount</targetReference></connector></start>`+strings.Replace(markAccount, "<elementReference>$Record.AccountId</elementReference>", "<stringValue>"+id+"</stringValue>", 1), 1), true)
				if c, b := rep.do("POST", flowActionsPath+"/ApprovalEdit", `{"inputs":[{}]}`, false); !strings.Contains(fmt.Sprint(b), "locked") && !strings.Contains(fmt.Sprint(b), "ENTITY_IS_LOCKED") {
					t.Errorf("flow: %d %v", c, b)
				}
			case "stale":
				if _, err := f.s.pool.Exec(t.Context(), "update sc_setup.process_instance_rows set status='Approved' where tenant_id=$1 and id=$2", f.tenant, r["instanceId"]); err != nil {
					t.Fatal(err)
				}
				if r = action(rep, "Removed", item); approvalError(r) != "INVALID_CROSS_REFERENCE_KEY" {
					t.Fatal(r)
				}
			case "delete", "bulkDelete":
				if kind == "bulkDelete" {
					p := bulkAs(t, f, f.user)
					bulkRun(t, f, p, bulk.JobSpec{Object: "Account", Operation: "delete"}, "Id\n"+id+"\n")
				} else if c, b := f.do("DELETE", "sobjects/Account/"+id, "", false); c != 204 {
					t.Fatal(c, b)
				}
				var n int
				if err := f.s.pool.QueryRow(t.Context(), "select count(*) from sc_setup.process_instance_rows where tenant_id=$1 and target_object_id=$2 and status='Pending'", f.tenant, id).Scan(&n); err != nil || n != 0 {
					t.Fatal(n, err)
				}
			case "first":
				ch := make(chan any, 2)
				for _, wi := range []string{item, workitem(r, 1)} {
					go func() {
						var b any
						defer func() { ch <- b }()
						_, b = f.do("POST", "process/approvals", `{"requests":[{"actionType":"Approve","contextId":"`+wi+`"}]}`, false)
					}()
				}
				got := fmt.Sprint(<-ch, <-ch)
				if strings.Count(got, "success:true") != 1 || !strings.Contains(got, "INVALID_CROSS_REFERENCE_KEY") {
					t.Fatal(got)
				}
			}
		})
	}
}
