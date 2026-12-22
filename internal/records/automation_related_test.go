package records

import (
	"context"
	"testing"

	"salescompel/internal/policy"
	"salescompel/internal/recordid"
)

func TestRelatedRecordIsSystemReadOutsideLimits(t *testing.T) {
	b := ruleFixture(t)
	fields := []string{"Id", "Name"}
	err := automationWrite(b, func(ctx context.Context, a *Automation, row SlotRow) error {
		caller := *a
		caller.principal.Perms = policy.Union(policy.PermissionSet{}) // no access to the object
		missing, err := recordid.New("001")
		if err != nil {
			t.Fatal(err)
		}
		if rec, err := caller.RelatedRecord(ctx, "Account", missing, fields, nil); err != nil || rec != nil {
			t.Fatal(rec, err)
		}
		for range 101 {
			rec, err := caller.RelatedRecord(ctx, "Account", row.ID(), fields, nil)
			if err != nil || rec["Name"] != "outer" || rec["Id"] != row.ID() {
				t.Fatal(rec, err)
			}
		}
		if u := unit(ctx); u.queries != 0 || u.queryRows != 0 {
			t.Fatalf("counted %d queries and %d rows", u.queries, u.queryRows)
		}
		id, err := a.Save(ctx, ModeSystem, "Contact", "", map[string]any{"LastName": "gone"})
		if err != nil {
			t.Fatal(err)
		}
		if err = a.Delete(ctx, ModeSystem, "Contact", id); err != nil {
			t.Fatal(err)
		}
		for object, id := range map[string]string{"Contact": id, "Account": "not an id"} {
			if rec, err := a.RelatedRecord(ctx, object, id, []string{"Id"}, nil); rec != nil || err != nil {
				t.Fatal(object, rec, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
