package records

import (
	"errors"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"testing"
)

func personFixture(t *testing.T, sharing string) (*binDB, map[string]any) {
	b := ruleFixture(t)
	if sharing == "" {
		sharing = metadata.AccessControlledByParent
	}
	_, err := b.pool.Exec(b.ctx, `INSERT INTO sc_sharing.object_settings(tenant_id,object_id,internal_access)
 SELECT tenant_id,id,CASE api_name WHEN 'Account' THEN $2 ELSE $3 END FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name IN ('Contact','Account')
 ON CONFLICT(tenant_id,object_id) DO UPDATE SET internal_access=excluded.internal_access`, b.p.Tenant, metadata.AccessNone, sharing)
	if err != nil {
		t.Fatal(err)
	}
	b.customObjects(nil, []metadata.FieldInput{{Object: "Contact", Name: "Tier__c", Label: "Tier", Type: "Text", Length: 40}, {Object: "Account", Name: "Ext__c", Label: "Ext", Type: "Text", Length: 40, ExternalID: true}})
	if err = metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		_, e := metadata.AddRecordTypeFieldTx(b.ctx, tx, b.p.Tenant, "Account")
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if err = metadata.EnablePersonAccounts(b.ctx, b.pool, b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	b.customObjects(nil, nil)
	return b, map[string]any{"RecordTypeId": b.text("select id from sc_setup.record_types where tenant_id=$1 and is_person_type"), "FirstName": "Ada", "LastName": "Smith", "PersonEmail": "ada@example.org"}
}
func personRefusal(b *binDB, obj, id string, d map[string]any, code, msg string) {
	b.t.Helper()
	err := b.attempt(func(db database) error {
		if id != "" {
			return update(b.ctx, db, b.p, obj, id, d)
		}
		_, e := create(b.ctx, db, b.p, obj, d)
		return e
	})
	var a *APIError
	if !errors.As(err, &a) || a.Code != code || a.Message != msg {
		b.t.Fatalf("want %s %s, got %+v", code, msg, err)
	}
}
func TestPersonAccountCreateMakesContact(t *testing.T) {
	b, d := personFixture(t, "")
	b.installRule("Contact", "Block", "ISNEW()", true, false)
	d["PersonMailingCity"] = "Boston"
	id := b.create("Account", d)
	if b.count(`select count(*) from accounts a join contacts c using(tenant_id) where a.tenant_id=$1 and a.id=$2 and c.account_id=a.id and c.id=a.person_contact_id and c.is_person_account and a.is_person_account and c.email=a.person_email and c.first_name=a.first_name and c.last_name=a.last_name and c.mailing_city='Boston' and c.owner_id=a.owner_id`, id) != 1 {
		t.Fatal("missing pair")
	}
}
func TestPersonAccountUpdateMirrors(t *testing.T) {
	b, d := personFixture(t, "")
	id := b.create("Account", d)
	b.update("Account", id, map[string]any{"PersonEmail": "new@example.org", "Tier__pc": "gold", "LastName": "Jones"})
	f, _ := b.p.Catalog.Field("Contact", "Tier__c")
	if b.count("select count(*) from contacts where tenant_id=$1 and account_id=$2 and email='new@example.org' and "+f.Column+"='gold' and last_name='Jones'", id) != 1 || b.text("select name from accounts where tenant_id=$1 and id=$2", id) != "Ada Jones" {
		t.Fatal("update")
	}
}
func TestPersonAccountNoOp(t *testing.T) {
	b, d := personFixture(t, "")
	id := b.create("Account", d)
	const q = "select xmin::text from contacts where tenant_id=$1 and account_id=$2"
	version := b.text(q, id)
	b.update("Account", id, map[string]any{"PersonEmail": d["PersonEmail"]})
	if b.text(q, id) != version {
		t.Fatal("unchanged email caused a Contact write")
	}
}
func TestPersonAccountNameNotWritable(t *testing.T) {
	b, d := personFixture(t, "")
	d["Name"] = "Bad"
	personRefusal(b, "Account", "", d, "INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: Name")
	delete(d, "Name")
	d["Salutation"] = "Dr."
	id := b.create("Account", d)
	if b.text("select name from accounts where tenant_id=$1 and id=$2", id) != "Ada Smith" {
		t.Fatal("name")
	}
	b.update("Account", b.create("Account", map[string]any{"Name": "Company"}), map[string]any{"Name": "New"})
	delete(d, "LastName")
	personRefusal(b, "Account", "", d, "REQUIRED_FIELD_MISSING", "Required value is missing")
}
func TestBusinessAccountRefusesPersonFields(t *testing.T) {
	b, _ := personFixture(t, "")
	personRefusal(b, "Account", "", map[string]any{"Name": "Co", "PersonEmail": "x@example.org"}, "INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: PersonEmail")
}
func TestPersonAccountKindChangeRefused(t *testing.T) {
	b, d := personFixture(t, "")
	personRefusal(b, "Account", b.create("Account", d), map[string]any{"RecordTypeId": b.text("select id from sc_setup.record_types where tenant_id=$1 and developer_name='Business_Account'")}, "FIELD_INTEGRITY_EXCEPTION", "Cannot change the record type between business and person accounts.")
}
func TestPersonContactDirectWriteRefused(t *testing.T) {
	b, d := personFixture(t, "")
	id := b.create("Account", d)
	const msg = "Cannot create or update a person contact directly. Use the person account instead."
	personRefusal(b, "Contact", "", map[string]any{"LastName": "Smith", "IsPersonAccount": true}, "FIELD_INTEGRITY_EXCEPTION", msg)
	personRefusal(b, "Contact", b.text("select person_contact_id from accounts where tenant_id=$1 and id=$2", id), map[string]any{"LastName": "Other"}, "FIELD_INTEGRITY_EXCEPTION", msg)
}
func TestBusinessContactCannotJoinPersonAccount(t *testing.T) {
	b, d := personFixture(t, "")
	personRefusal(b, "Contact", "", map[string]any{"LastName": "Smith", "AccountId": b.create("Account", d)}, "FIELD_INTEGRITY_EXCEPTION", "Cannot associate a contact with a person account.")
}
func TestPersonAccountUpsertCreatesOneContact(t *testing.T) {
	b, d := personFixture(t, "")
	id, newRow, e := b.upsert("Account", "Ext__c", "123", d)
	if e != nil || !newRow {
		t.Fatal(e)
	}
	cid := b.text("select person_contact_id from accounts where tenant_id=$1 and id=$2", id)
	d["LastName"] = "Jones"
	next, newRow, e := b.upsert("Account", "Ext__c", "123", d)
	if e != nil || newRow || next != id || b.count("select count(*) from contacts where tenant_id=$1") != 1 || b.text("select last_name from contacts where tenant_id=$1 and id=$2", cid) != "Jones" {
		t.Fatal(next, newRow, e)
	}
}
func TestPersonAccountRollbackLeavesNoContact(t *testing.T) {
	b, d := personFixture(t, "")
	b.installRule("Account", "Block", "ISNEW()", true, false)
	ruleFailure(t, b.attempt(func(db database) error { _, e := create(b.ctx, db, b.p, "Account", d); return e }))
	if b.count("select count(*) from contacts where tenant_id=$1") != 0 {
		t.Fatal("orphan")
	}
}
func TestPersonAccountOwnerTransfer(t *testing.T) {
	for _, mode := range []string{metadata.AccessControlledByParent, metadata.AccessNone} {
		t.Run(mode, func(t *testing.T) {
			b, d := personFixture(t, mode)
			owd := map[string]string{"Account": metadata.AccessNone, "Contact": mode}
			user := func(base string) Principal {
				u := b.p
				u.User = testUserID(base)
				b.leadUser(u.User)
				u.Sharing = policy.NewSharing(owd)
				b.do(func(db database) {
					var err error
					u.Perms, _, err = policy.LoadPermissions(b.ctx, db, u.Tenant, u.User)
					if err != nil {
						t.Fatal(err)
					}
				})
				return u
			}
			old, next := user("005000000000PA1"), user("005000000000PA2")
			d["OwnerId"] = old.User
			id := b.create("Account", d)
			check := func(owner, other Principal) {
				t.Helper()
				for _, obj := range []string{"Account", "Contact"} {
					q := "SELECT Id FROM " + obj
					if len(b.query(owner, q)) != 1 || len(b.query(other, q)) != 0 || b.text("select owner_id from "+obj+"s where tenant_id=$1") != owner.User {
						t.Fatal(obj, owner.User)
					}
				}
			}
			check(old, next)
			b.update("Account", id, map[string]any{"OwnerId": next.User})
			check(next, old)
		})
	}
}

func TestPersonAccountNotEnabled(t *testing.T) {
	// Keep the pre-enable snapshot, where even the person fields are absent.
	b := ruleFixture(t)
	if err := metadata.EnablePersonAccounts(b.ctx, b.pool, b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	rt := b.text("select id from sc_setup.record_types where tenant_id=$1 and is_person_type")
	personRefusal(b, "Account", "", map[string]any{"RecordTypeId": rt, "LastName": "Smith"}, "FEATURENOTENABLED", "Person accounts are not enabled for this organization.")
}
