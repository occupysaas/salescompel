package records

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// A delete copies the record and the rows its Cascade lookups remove into
// the bin, records the SetNull lookups it clears on the root, and moves the
// timestamps (D30-09, D30-10).
func TestDeleteMovesToBin(t *testing.T) {
	b := newBinDB(t)
	b.customObjects([]string{"Parent__c", "Child__c", "Ref__c"}, []metadata.FieldInput{
		{Object: "Child__c", Name: "Parent__c", Label: "Parent", Type: "MasterDetail", ReferenceTo: "Parent__c"},
		{Object: "Ref__c", Name: "Pointer__c", Label: "Pointer", Type: "Lookup", ReferenceTo: "Parent__c"},
	})
	parent := b.create("Parent__c", map[string]any{"Name": "P"})
	child := b.create("Child__c", map[string]any{"Name": "C", "Parent__c": parent})
	ref := b.create("Ref__c", map[string]any{"Name": "R", "Pointer__c": parent})

	deleter := b.p
	deleter.User = "005000000000002AAA"
	creator := b.p.User
	b.p = deleter
	b.mustRemove("Parent__c", parent[:15])

	if b.live("Parent__c", parent) || b.live("Child__c", child) {
		t.Fatal("live rows remain")
	}
	root, kid := b.binRow("Parent__c", parent), b.binRow("Child__c", child)
	if !root.found || !kid.found {
		t.Fatal("bin rows missing", root, kid)
	}
	for _, e := range []binEntry{root, kid} {
		if e.root != parent || !e.deleted || e.deletedBy != deleter.User {
			t.Fatal("bin row", e)
		}
		// D30-09: the delete time is the last-modified date and modstamp;
		// the last-modified user stays.
		if !e.modified.Equal(e.deletedAt) || !e.modstamp.Equal(e.deletedAt) || e.modifiedBy != creator {
			t.Fatal("bin timestamps", e)
		}
	}
	if want := []Link{{Object: "Ref__c", ID: ref, Field: "Pointer__c", Value: parent}}; !reflect.DeepEqual(root.links, want) {
		t.Fatalf("restore_links %+v, want %+v", root.links, want)
	}
	if kid.rawLinks != nil {
		t.Fatal("a cascaded row carries restore_links", *kid.rawLinks)
	}
	// D30-10: the cleared row moves to the delete time; its user stays.
	refObject := b.object("Ref__c")
	pointer := ""
	for _, f := range refObject.Fields {
		if f.Name == "Pointer__c" {
			pointer = pgx.Identifier{f.Column}.Sanitize()
		}
	}
	refTable := refObject.TableSQL()
	if got := b.text("SELECT concat_ws('|',coalesce("+pointer+",'null'),last_modified_by_id,(last_modified_date=$3)::text,(system_modstamp=$3)::text) FROM "+refTable+" WHERE tenant_id=$1 AND id=$2", ref, root.deletedAt); got != "null|"+creator+"|true|true" {
		t.Fatal("cleared lookup row", got)
	}
}

// Refusals still refuse, and nothing reaches the bin.
func TestDeleteRefusalsUnchanged(t *testing.T) {
	b := newBinDB(t)
	b.customObjects([]string{"Parent__c", "Holder__c"}, []metadata.FieldInput{
		{Object: "Holder__c", Name: "Parent__c", Label: "Parent", Type: "Lookup", ReferenceTo: "Parent__c", DeleteBehavior: "Restrict"},
	})
	parent := b.create("Parent__c", map[string]any{"Name": "P"})
	b.create("Holder__c", map[string]any{"Name": "H", "Parent__c": parent})
	book := b.create("Pricebook2", map[string]any{"Name": "Used", "IsActive": true})
	b.create("Opportunity", map[string]any{"Name": "Deal", "StageName": "Qualify", "CloseDate": "2030-12-31", "Pricebook2Id": book})
	campaign := b.create("Campaign", map[string]any{"Name": "C"})
	status := b.text("SELECT id FROM public.campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2 AND is_default", campaign)
	account := b.create("Account", map[string]any{"Name": "Acme"})
	contact := b.create("Contact", map[string]any{"LastName": "Kept", "AccountId": account})
	b.create("Opportunity", map[string]any{"Name": "Zeta", "StageName": "Closed Won", "CloseDate": "2030-12-31", "AccountId": account})
	b.create("Opportunity", map[string]any{"Name": "Alpha", "StageName": "Closed Won", "CloseDate": "2030-12-31", "AccountId": account})
	b.create("Opportunity", map[string]any{"Name": "Open", "StageName": "Qualify", "CloseDate": "2030-12-31", "AccountId": account})
	for _, tc := range []struct{ object, id, code, message string }{
		{"Parent__c", parent, "DELETE_FAILED", "Record is referenced by another record"},
		{"Pricebook2", book, "DELETE_FAILED", "Record is referenced by another record"},
		{"Pricebook2", b.standardBook(), "DELETE_FAILED", "The standard price book cannot be deleted"},
		{"CampaignMemberStatus", status, "DELETE_FAILED", "We couldn't delete the selected campaign member status because it's the default. Select a new default status first."},
		// D30-12: the names of the closed-won opportunities, sorted.
		{"Account", account, "DELETE_FAILED", "Your attempt to delete Acme could not be completed because some opportunities in that account were closed won. The opportunities that could not be deleted are shown below.: Alpha, Zeta\n"},
	} {
		err := b.remove(tc.object, tc.id)
		api := apiError(t, err)
		if api.Status != 400 || api.Code != tc.code || api.Message != tc.message {
			t.Fatalf("%s: %+v", tc.object, api)
		}
		if !b.live(tc.object, tc.id) || b.binCount(tc.id, tc.object) != 0 {
			t.Fatal(tc.object, "was deleted or reached the bin")
		}
	}
	if !b.live("Contact", contact) || b.binCount(account, "Contact", "Opportunity") != 0 {
		t.Fatal("a refused Account delete removed its children")
	}
}

// Rows older than the 15-day retention leave the bin with their cascaded
// rows; younger ones stay. A delete purges a bounded batch itself.
func TestPurgeBin(t *testing.T) {
	b := newBinDB(t)
	family := []string{"Account", "Contact"}
	roots := map[string]string{}
	contacts := map[string]string{}
	for _, name := range []string{"old", "older", "young", "later"} {
		roots[name] = b.create("Account", map[string]any{"Name": name})
		contacts[name] = b.create("Contact", map[string]any{"LastName": name, "AccountId": roots[name]})
	}
	for _, name := range []string{"old", "older", "young"} {
		b.mustRemove("Account", roots[name])
	}
	b.age(roots["old"], 16, family...)
	b.age(roots["older"], 20, family...)
	b.age(roots["young"], 14, family...)
	b.do(func(db database) {
		if err := purgeBin(b.ctx, db, b.p, 1); err != nil {
			t.Fatal(err)
		}
	})
	if b.binCount(roots["older"], family...) != 0 || b.binCount(roots["old"], family...) != 2 {
		t.Fatal("limit 1 must purge the oldest root only, with its contact")
	}
	b.do(func(db database) {
		if err := purgeBin(b.ctx, db, b.p, 100); err != nil {
			t.Fatal(err)
		}
	})
	if b.binCount(roots["old"], family...) != 0 || b.binCount(roots["young"], family...) != 2 {
		t.Fatal("16 days must be purged and 14 kept")
	}
	b.age(roots["young"], 16, family...)
	b.mustRemove("Account", roots["later"])
	if b.binCount(roots["young"], family...) != 0 || b.binCount(roots["later"], family...) != 2 {
		t.Fatal("a delete must purge expired roots of its tenant")
	}
}

// D30-13: a deleted record answers ENTITY_IS_DELETED to PATCH, DELETE and
// lookups, NOT_FOUND to GET; past the retention it is unknown.
func TestDeletedEntity(t *testing.T) {
	b := newBinDB(t)
	account := b.create("Account", map[string]any{"Name": "Gone"})
	other := b.create("Account", map[string]any{"Name": "Other"})
	contact := b.create("Contact", map[string]any{"LastName": "Gone", "AccountId": other})
	kept := b.create("Contact", map[string]any{"LastName": "Kept", "AccountId": other})
	b.mustRemove("Contact", contact)
	b.mustRemove("Account", account)
	deleted := func(status int) func(error) bool {
		return func(err error) bool {
			var api *APIError
			return errors.As(err, &api) && api.Status == status && api.Code == "ENTITY_IS_DELETED" && api.Message == "entity is deleted" && api.Fields != nil && len(api.Fields) == 0
		}
	}
	notFound := func(err error) bool {
		var api *APIError
		return errors.As(err, &api) && api.Status == 404 && api.Code == "NOT_FOUND"
	}
	for _, tc := range []struct {
		name string
		run  func(db database) error
		want func(error) bool
	}{
		{"update", func(db database) error {
			return update(b.ctx, db, b.p, "Contact", contact, map[string]any{"LastName": "X"})
		}, deleted(404)},
		{"update by 15 characters", func(db database) error {
			return update(b.ctx, db, b.p, "Contact", contact[:15], map[string]any{"LastName": "X"})
		}, deleted(404)},
		{"delete", func(db database) error { return deleteRecord(b.ctx, db, b.p, "Contact", contact) }, deleted(404)},
		{"create with the lookup", func(db database) error {
			_, err := create(b.ctx, db, b.p, "Contact", map[string]any{"LastName": "New", "AccountId": account})
			return err
		}, deleted(400)},
		{"create an opportunity with the lookup", func(db database) error {
			_, err := create(b.ctx, db, b.p, "Opportunity", map[string]any{"Name": "D", "StageName": "Qualify", "CloseDate": "2030-12-31", "AccountId": account[:15]})
			return err
		}, deleted(400)},
		{"update with the lookup", func(db database) error {
			return update(b.ctx, db, b.p, "Contact", kept, map[string]any{"AccountId": account})
		}, deleted(400)},
		{"read", func(db database) error {
			_, err := b.tx(db).Read(b.ctx, "Contact", contact)
			var api *APIError
			if errors.As(err, &api) && api.Message != "The requested resource does not exist" {
				t.Errorf("read message %q", api.Message)
			}
			return err
		}, notFound},
	} {
		if err := b.attempt(tc.run); !tc.want(err) {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	b.age(contact, 16, "Contact")
	if err := b.attempt(func(db database) error {
		return update(b.ctx, db, b.p, "Contact", contact, map[string]any{"LastName": "X"})
	}); !notFound(err) {
		t.Fatal("expired bin row", err)
	}
}

func (b *binDB) tx(db database) *Tx {
	exec, err := policy.ForAPI(b.p, "65.0")
	if err != nil {
		b.t.Fatal(err)
	}
	return &Tx{db: db.(pgx.Tx), principal: b.p, catalog: *b.p.Catalog, execution: exec}
}

// A delete never waits on another transaction's purge: tx1 purges an
// expired root and stays open while tx2 deletes in the same tenant. The lock
// timeout only ends a hang; nothing here measures time.
func TestPurgeDoesNotBlockDeletes(t *testing.T) {
	b := newBinDB(t)
	expired := b.create("Account", map[string]any{"Name": "Expired"})
	b.create("Contact", map[string]any{"LastName": "Expired", "AccountId": expired})
	b.mustRemove("Account", expired)
	b.age(expired, 16, "Account", "Contact")
	first := b.create("Account", map[string]any{"Name": "First"})
	second := b.create("Account", map[string]any{"Name": "Second"})
	begin := func() pgx.Tx {
		tx, err := b.pool.Begin(b.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(b.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", b.p.Tenant); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	tx1 := begin()
	defer tx1.Rollback(b.ctx)
	if err := deleteRecord(b.ctx, tx1, b.p, "Account", first); err != nil {
		t.Fatal(err)
	}
	tx2 := begin()
	defer tx2.Rollback(b.ctx)
	if _, err := tx2.Exec(b.ctx, "SET LOCAL lock_timeout = '30s'"); err != nil {
		t.Fatal(err)
	}
	if err := deleteRecord(b.ctx, tx2, b.p, "Account", second); err != nil {
		t.Fatal("the second delete waited on the first one's purge:", err)
	}
	if err := tx2.Commit(b.ctx); err != nil {
		t.Fatal(err)
	}
	if err := tx1.Commit(b.ctx); err != nil {
		t.Fatal(err)
	}
	if b.binCount(expired, "Account", "Contact") != 0 || b.binCount(first, "Account") != 1 || b.binCount(second, "Account") != 1 {
		t.Fatal("bin after both deletes")
	}
}
