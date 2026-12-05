package platform

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/metadata"
)

// setProfileObject changes one Standard User object grant and bumps the
// tenant revision so the next request reloads permissions.
func setProfileObject(t *testing.T, f writeFixture, object, assignment string) {
	t.Helper()
	err := f.s.tenantTx(context.Background(), f.tenant, func(tx pgx.Tx, _ metadata.Snapshot) error {
		tag, err := tx.Exec(context.Background(), `UPDATE sc_setup.object_permissions o SET `+assignment+`
     FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User'
     AND o.tenant_id=p.tenant_id AND o.parent_id=p.permission_set_id AND o.sobject_type=$2`, f.tenant, object)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			t.Fatalf("changed %d %s grants", tag.RowsAffected(), object)
		}
		_, err = tx.Exec(context.Background(), "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Contact role writes need Opportunity Edit and Contact Read object
// permissions, not only sharing access (Plan 38 record, "Contact roles").
// The user keeps full OpportunityContactRole permissions and sees both
// records through sharing (Opportunity default Edit, own Contact).
func TestOpportunityContactRoleWritesNeedParentObjectPermissions(t *testing.T) {
	const none = "permissions_read=false,permissions_create=false,permissions_edit=false,permissions_delete=false"
	for _, tc := range []struct {
		name, object, assignment string
		create, change           string
	}{
		{"Opportunity read only", "Opportunity", "permissions_edit=false,permissions_delete=false", "INSUFFICIENT_ACCESS_OR_READONLY", "INSUFFICIENT_ACCESS_OR_READONLY"},
		{"no Opportunity access", "Opportunity", none, "INVALID_CROSS_REFERENCE_KEY", "NOT_FOUND"},
		{"no Contact access", "Contact", none, "INVALID_CROSS_REFERENCE_KEY", "INVALID_CROSS_REFERENCE_KEY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWriteFixture(t)
			peer := sharingUser(t, f, "ocr-perm-peer", "Standard User")
			setOWD(t, f, "Opportunity", "Edit")
			opp := sharedOpportunity(t, f, f.user, "")
			c := mustCreate(t, f, peer, "Contact", map[string]any{"LastName": "C"})
			role := mustCreate(t, f, peer, "OpportunityContactRole", map[string]any{"OpportunityId": opp, "ContactId": c})
			setProfileObject(t, f, tc.object, tc.assignment)

			_, e := createAs(t, f, peer, "OpportunityContactRole", map[string]any{"OpportunityId": opp, "ContactId": c, "IsPrimary": true})
			wantCode(t, "create", e, tc.create)
			wantCode(t, "update", updateAs(t, f, peer, "OpportunityContactRole", role, map[string]any{"Role": "Decision Maker"}), tc.change)
			wantCode(t, "delete", deleteAs(t, f, peer, "OpportunityContactRole", role), tc.change)
			// The owner of both parents still can.
			if e := updateAs(t, f, f.user, "OpportunityContactRole", role, map[string]any{"Role": "Decision Maker"}); e != nil {
				t.Fatal(e)
			}
		})
	}
}
