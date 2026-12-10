package records

import "testing"

func loadUserBody(username string) map[string]any {
	return map[string]any{"Username": username, "LastName": "Migrated", "Alias": "mig", "Email": username,
		"ProfileId": "", "TimeZoneSidKey": "America/Los_Angeles", "LocaleSidKey": "en_US",
		"LanguageLocaleKey": "en_US", "EmailEncodingKey": "UTF-8", "IsActive": false}
}

// A load-mode User insert keeps a valid source Id and creates the user
// inactive with no usable password; outside load mode Id is refused.
func TestLoadModeUserKeepsID(t *testing.T) {
	b := newBinDB(t)
	profile := b.text("SELECT id FROM sc_setup.profiles WHERE tenant_id=$1 AND name='Standard User'")
	source := testUserID("005000000000LU1")

	body := loadUserBody(b.p.Tenant + ".plain@example.invalid")
	body["ProfileId"], body["Id"] = profile, source
	if _, err := b.createAs(b.p, "User", body); err == nil {
		t.Fatal("normal mode accepted Id on a User insert")
	}

	body = loadUserBody(b.p.Tenant + ".load@example.invalid")
	body["ProfileId"], body["Id"] = profile, source
	id, err := b.createAs(b.loader(), "User", body)
	if err != nil {
		t.Fatal(err)
	}
	if id != source {
		t.Fatalf("id %s, want source %s", id, source)
	}
	if n := b.count("SELECT count(*) FROM sc_setup.users WHERE tenant_id=$1 AND id=$2 AND NOT is_active", source); n != 1 {
		t.Fatalf("inactive users with source id: %d", n)
	}
	if n := b.count("SELECT count(*) FROM public.users WHERE tenant_id=$1 AND id=$2 AND password_hash=''", source); n != 1 {
		t.Fatalf("credential rows without password: %d", n)
	}

	body = loadUserBody(b.p.Tenant + ".bad@example.invalid")
	body["ProfileId"], body["Id"] = profile, testUserID("001000000000LU2")
	if _, err := b.createAs(b.loader(), "User", body); err == nil {
		t.Fatal("load mode accepted an Id of another object")
	} else {
		wantCode(t, err, "MALFORMED_ID")
	}
}

func TestLoadCreateable(t *testing.T) {
	cases := []struct {
		object string
		f      Field
		want   bool
	}{
		{"Account", Field{Name: "Name", Createable: true}, true},
		{"Account", Field{Name: "CreatedDate"}, true},
		{"Account", Field{Name: "LastModifiedById"}, true},
		{"Account", Field{Name: "SystemModstamp"}, false},
		{"Account", Field{Name: "IsDeleted"}, false},
		{"Account", Field{Name: "Id", Createable: true}, false},
		{"Opportunity", Field{Name: "IsWon"}, true},
		{"Lead", Field{Name: "ConvertedDate"}, true},
		{"OpportunityHistory", Field{Name: "StageName"}, true},
	}
	for _, c := range cases {
		if got := LoadCreateable(c.object, c.f); got != c.want {
			t.Errorf("%s.%s: %v, want %v", c.object, c.f.Name, got, c.want)
		}
	}
}
