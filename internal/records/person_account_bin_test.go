package records

import (
	"errors"
	"testing"
)

func personBinPair(t *testing.T) (*binDB, string, string) {
	b, d := personFixture(t, "")
	a := b.create("Account", d)
	return b, a, b.text("select person_contact_id from accounts where tenant_id=$1 and id=$2", a)
}

func TestPersonAccountDeleteTakesContact(t *testing.T) {
	b, a, c := personBinPair(t)
	b.mustRemove("Account", a)
	if b.live("Account", a) || b.live("Contact", c) || b.binRow("Account", a).root != a || b.binRow("Contact", c).root != a {
		t.Fatal("expected both rows in the bin under the Account")
	}
}

func TestPersonContactDeleteRefused(t *testing.T) {
	b, a, c := personBinPair(t)
	err := b.remove("Contact", c)
	var api *APIError
	if !errors.As(err, &api) || api.Code != "DELETE_FAILED" || api.Message != "Cannot delete a person contact directly. Delete the person account instead." {
		t.Fatalf("unexpected direct delete result: %+v", err)
	}
	if !b.live("Account", a) || !b.live("Contact", c) {
		t.Fatal("refusal lost a row")
	}
}

func TestPersonAccountUndeleteRestoresContact(t *testing.T) {
	b, a, c := personBinPair(t)
	b.mustRemove("Account", a)
	failed(b, b.undelete(c)[0], c, "UNDELETE_FAILED", childAlone)
	succeeded(b, b.undelete(a)[0], a)
	if b.count(`select count(*) from accounts a join contacts c using(tenant_id)
 where a.tenant_id=$1 and a.id=$2 and c.id=$3 and a.person_contact_id=c.id and c.account_id=a.id and a.is_person_account and c.is_person_account`, a, c) != 1 {
		t.Fatal("original person pair was not restored")
	}
}

func TestPersonAccountEmptyBin(t *testing.T) {
	b, a, c := personBinPair(t)
	b.mustRemove("Account", a)
	succeeded(b, b.empty(a)[0], a)
	if b.live("Account", a) || b.live("Contact", c) || b.binRow("Account", a).found || b.binRow("Contact", c).found {
		t.Fatal("person rows remain after purge")
	}
}
