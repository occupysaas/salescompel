package platform

import (
	"context"
	"os"
	"reflect"
	"testing"
)

// The ordered membership optimization must not count private records, hidden
// field matches or duplicate matching fields toward LIMIT/OFFSET.
func TestSearchOrderedMembershipSecurity(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "ordered-searcher", "Standard User")
	setOWD(t, f, "Account", "None")
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Membermarker Z"})
	visible := []string{}
	for _, name := range []string{"Membermarker C", "Membermarker B", "Membermarker A"} {
		visible = append(visible, mustCreate(t, f, user, "Account", map[string]any{"Name": name, "BillingCity": "Membermarker"}))
	}
	contact := mustCreate(t, f, user, "Contact", map[string]any{"LastName": "Readablemarker", "Email": "mailmarker@example.invalid"})
	ctx := context.Background()
	if _, err := f.s.pool.Exec(ctx, `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Contact.Email'`, f.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.pool.Exec(ctx, `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant); err != nil {
		t.Fatal(err)
	}
	runtime, err := OpenRuntime(ctx, StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	f.s = runtime
	got := searchIDs(searchAs(t, f, user, "membermarker", "", "SELECT Id,Name FROM Account ORDER BY Name DESC LIMIT 2 OFFSET 1"))
	if !reflect.DeepEqual(got, visible[1:]) {
		t.Fatalf("ordered visible membership: %v want %v", got, visible[1:])
	}
	if got := searchAs(t, f, user, "mailmarker", "", "SELECT Id FROM Contact ORDER BY Name"); len(got) != 0 {
		t.Fatal("hidden field matched", got)
	}
	if got := searchIDs(searchAs(t, f, user, "readablemarker", "", "SELECT Id FROM Contact ORDER BY Name")); !reflect.DeepEqual(got, []string{contact}) {
		t.Fatal("readable contact missing", got)
	}
	if got := searchAs(t, f, user, "absentmarker", "", "SELECT Id FROM Account ORDER BY Name"); len(got) != 0 {
		t.Fatal("empty membership matched", got)
	}
}
