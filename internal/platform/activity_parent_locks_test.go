package platform

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	soqlpkg "salescompel/internal/soql"
)

// Changing the owner of a record that follows its parent needs what any
// transfer needs (D34-09): Edit through the parent is not enough.
func TestParentEditCannotTransfer(t *testing.T) {
	f := newActivityAccessFixture(t)
	f.share(t, "Edit")
	for object, data := range map[string]map[string]any{
		"Task":       {"Subject": "Call", "WhatId": f.parent},
		"Event":      {"Subject": "Visit", "StartDateTime": "2026-12-11T09:00:00Z", "EndDateTime": "2026-12-11T10:00:00Z", "WhatId": f.parent},
		"Note":       {"Title": "Plan", "ParentId": f.parent},
		"Attachment": {"Name": "a.txt", "Body": "YQ==", "ParentId": f.parent},
	} {
		t.Run(object, func(t *testing.T) {
			id := mustCreate(t, f.writeFixture, f.owner, object, data)
			take := map[string]any{"OwnerId": f.peer}
			wantCode(t, "peer transfer", updateAs(t, f.writeFixture, f.peer, object, id, take), "INSUFFICIENT_ACCESS_OR_READONLY")
			if got := ownerOf(t, f.writeFixture, object, id); got != f.owner {
				t.Fatalf("owner %s after a refused transfer", got)
			}
			// Naming the current owner is not a transfer.
			if err := updateAs(t, f.writeFixture, f.peer, object, id, map[string]any{"OwnerId": f.owner}); err != nil {
				t.Fatalf("same owner: %v", err)
			}
			if err := updateAs(t, f.writeFixture, f.owner, object, id, take); err != nil {
				t.Fatalf("owner transfer: %v", err)
			}
			if err := updateAs(t, f.writeFixture, f.user, object, id, map[string]any{"OwnerId": f.owner}); err != nil {
				t.Fatalf("Modify All transfer: %v", err)
			}
		})
	}
}

// A user above the owner may transfer, as for other owned records.
func TestManagerTransfersActivity(t *testing.T) {
	f := newWriteFixture(t)
	_, mid, rep, _ := hierarchy(t, f)
	setOWD(t, f, "Account", "None")
	account := mustCreate(t, f, rep, "Account", map[string]any{"Name": "Rep's"})
	id := mustCreate(t, f, rep, "Task", map[string]any{"Subject": "Call", "WhatId": account})
	if err := updateAs(t, f, mid, "Task", id, map[string]any{"OwnerId": mid}); err != nil {
		t.Fatalf("manager transfer: %v", err)
	}
	if got := ownerOf(t, f, "Task", id); got != mid {
		t.Fatalf("owner %s, want %s", got, mid)
	}
}

// A link to a parent the caller can't read is refused without waiting for
// that parent's lock, which would tell that the record exists.
func TestActivityHiddenParentNotLocked(t *testing.T) {
	f := newWriteFixture(t)
	owner := sharingUser(t, f, "hidden-owner", "Standard User")
	peer := sharingUser(t, f, "hidden-peer", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	opp := mustCreate(t, f, owner, "Opportunity", opportunityData())
	task := mustCreate(t, f, peer, "Task", map[string]any{"Subject": "Mine"})
	tx, err := f.s.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(context.Background(), "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, opp); err != nil {
		t.Fatal(err)
	}
	// Only a write that waits for the lock reaches the deadline.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	link := map[string]any{"WhatId": opp}
	for name, write := range map[string]activityOperation{
		"create": func(ctx context.Context, s *Store, p Principal) error {
			_, err := s.recordTx(p).Create(ctx, "Task", link)
			return err
		},
		"update": func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "Task", task, link)
		},
		"upsert": func(ctx context.Context, s *Store, p Principal) error {
			_, _, err := s.recordTx(p).UpsertBy(ctx, "Task", "Id", task, link, nil)
			return err
		},
	} {
		err := f.s.within(ctx, Principal{Tenant: f.tenant, User: peer}, func(s *Store, p Principal) error { return write(ctx, s, p) })
		wantCode(t, name, err, "INVALID_CROSS_REFERENCE_KEY")
	}
}

// An upsert locks the activity's parent before the activity, as an update
// does, so it can't deadlock with a move of that parent.
func TestTaskUpsertConcurrentOpportunityMove(t *testing.T) {
	f := newWriteFixture(t)
	_, opp, _, task := contactQuoteTask(t, f)
	account := taskAccount(t, f)
	runActivityContenders(t, f, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", opp,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "Opportunity", opp, map[string]any{"AccountId": account})
		},
		func(ctx context.Context, s *Store, p Principal) error {
			_, _, err := s.recordTx(p).UpsertBy(ctx, "Task", "Id", task, map[string]any{"WhatId": opp, "Subject": "Upserted"}, nil)
			return err
		})
	if !t.Failed() {
		assertConversionFields(t, conversionRow(t, f, "Task", task), map[string]any{"AccountId": account, "Subject": "Upserted"})
	}
}

// The parent an upsert locked must still be the activity's when the activity
// is locked; otherwise the caller retries.
func TestTaskUpsertParentChanged(t *testing.T) {
	f := newWriteFixture(t)
	contact, opp, _, task := contactQuoteTask(t, f)
	other := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	var upsert error
	runActivityContenders(t, f, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", opp,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "Task", task, map[string]any{"WhatId": other})
		},
		func(ctx context.Context, s *Store, p Principal) error {
			_, _, upsert = s.recordTx(p).UpsertBy(ctx, "Task", "Id", task, map[string]any{"WhoId": contact}, nil)
			return nil
		})
	wantCode(t, "upsert", upsert, "UNABLE_TO_LOCK_ROW")
}

// idCondition matches a condition on id, not on tenant_id.
var idCondition = regexp.MustCompile(`\bid\)?(::text)? = `)

// Reading a parent's Name looks the parent up by its key and doesn't read
// every possible target table in full.
func TestPolyParentUsesKey(t *testing.T) {
	f := newWriteFixture(t)
	contact := taskContact(t, f, f.account)
	ctx := context.Background()
	for _, q := range []string{"SELECT Parent.Name FROM Note LIMIT 1", "SELECT What.Name FROM Task LIMIT 1", "SELECT Who.Name FROM Event LIMIT 1"} {
		err := f.s.within(ctx, Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
			if strings.Contains(q, "Who") {
				// Enough rows that only the key is cheap; rolled back below.
				if _, err := s.tx.Exec(ctx, `INSERT INTO public.contacts(tenant_id,id,last_name,owner_id)
 SELECT tenant_id,'003'||lpad(g::text,15,'0'),last_name,owner_id FROM public.contacts, generate_series(1,5000) g WHERE tenant_id=$1 AND id=$2`, f.tenant, contact); err != nil {
					return err
				}
				if _, err := s.tx.Exec(ctx, "ANALYZE public.contacts"); err != nil {
					return err
				}
			}
			parsed, err := soqlpkg.Parse(q)
			if err != nil {
				return err
			}
			bound, err := soqlpkg.Bind(parsed, *p.Catalog, p, nil)
			if err != nil {
				return err
			}
			plan, err := soqlpkg.Compile(bound)
			if err != nil {
				return err
			}
			var raw []byte
			if err = s.tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+plan.Stmt.SQL, plan.Stmt.Args...).Scan(&raw); err != nil {
				return err
			}
			var tree any
			if err = json.Unmarshal(raw, &tree); err != nil {
				return err
			}
			targets, byKey := 0, false
			walkPlan(tree, func(node map[string]any) {
				table, _ := node["Relation Name"].(string)
				if table == "" || table == "notes" || table == "tasks" || table == "events" {
					return
				}
				targets++
				cond, _ := node["Index Cond"].(string)
				filter, _ := node["Filter"].(string)
				if !idCondition.MatchString(cond + " " + filter) {
					t.Errorf("%s: %s is read without a condition on its id", q, table)
				}
				byKey = byKey || table == "contacts" && idCondition.MatchString(cond)
			})
			if targets < 2 {
				t.Errorf("%s: %d targets in the plan", q, targets)
			}
			if strings.Contains(q, "Who") && !byKey {
				t.Errorf("%s: contacts aren't looked up by key:\n%s", q, raw)
			}
			return errRollback
		})
		if !errors.Is(err, errRollback) {
			t.Fatal(q, err)
		}
	}
}

func walkPlan(v any, visit func(map[string]any)) {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			walkPlan(e, visit)
		}
	case map[string]any:
		visit(v)
		for _, e := range v {
			walkPlan(e, visit)
		}
	}
}
