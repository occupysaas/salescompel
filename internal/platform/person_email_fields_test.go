package platform

import (
	"fmt"
	"testing"
)

// The opt-out and bounce fields of Contact and Lead have the documented
// types and flags; a Lead's bounce fields can only be updated (D80-15).
func TestPersonEmailFieldFlags(t *testing.T) {
	f := newWriteFixture(t)
	for _, object := range []string{"Contact", "Lead"} {
		code, body := f.do("GET", "sobjects/"+object+"/describe", "", false)
		if code != 200 {
			t.Fatal(code, body)
		}
		got := map[string]string{}
		for _, raw := range body.(map[string]any)["fields"].([]any) {
			d := raw.(map[string]any)
			got[d["name"].(string)] = fmt.Sprint(d["type"], " length=", d["length"], " nillable=", d["nillable"], " create=", d["createable"], " update=", d["updateable"])
		}
		create := object == "Contact"
		for name, want := range map[string]string{
			"HasOptedOutOfEmail": "boolean length=0 nillable=false create=true update=true",
			"EmailBouncedDate":   fmt.Sprint("datetime length=0 nillable=true create=", create, " update=true"),
			"EmailBouncedReason": fmt.Sprint("string length=255 nillable=true create=", create, " update=true"),
		} {
			if got[name] != want {
				t.Errorf("%s.%s: %s, want %s", object, name, got[name], want)
			}
		}
	}
	const at, reason = "2027-01-02T03:04:05.000+0000", "550 5.1.1 no such user"
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Bounced", "HasOptedOutOfEmail": true, "EmailBouncedDate": at, "EmailBouncedReason": reason})
	stored := func(table, id string) string {
		return storedText(t, f, `SELECT concat_ws('/',has_opted_out_of_email::text,to_char(email_bounced_date AT TIME ZONE 'UTC','YYYY-MM-DD HH24:MI:SS'),email_bounced_reason) FROM `+table+` WHERE tenant_id=$1 AND id=$2`, id)
	}
	const all = "true/2027-01-02 03:04:05/" + reason
	if got := stored("contacts", contact); got != all {
		t.Errorf("contact %q", got)
	}
	for name, value := range map[string]string{"EmailBouncedDate": at, "EmailBouncedReason": reason} {
		_, err := createAs(t, f, f.user, "Lead", map[string]any{"LastName": "Refused", "Company": "Acme", name: value})
		if !isAPICode(err, "INVALID_FIELD_FOR_INSERT_UPDATE") {
			t.Errorf("lead created with %s: %v", name, err)
		}
	}
	lead := mustCreate(t, f, f.user, "Lead", map[string]any{"LastName": "Bounced", "Company": "Acme"})
	if got := stored("leads", lead); got != "false" {
		t.Errorf("new lead %q", got)
	}
	mustChange(t, f, "Lead", lead, map[string]any{"HasOptedOutOfEmail": true, "EmailBouncedDate": at, "EmailBouncedReason": reason})
	if got := stored("leads", lead); got != all {
		t.Errorf("lead %q", got)
	}

	// Delete and undelete keep all three.
	for object, id := range map[string]string{"Contact": contact, "Lead": lead} {
		table := map[string]string{"Contact": "contacts", "Lead": "leads"}[object]
		if err := deleteAs(t, f, f.user, object, id); err != nil {
			t.Fatal(err)
		}
		if got := stored("sc_bin."+table, id); got != all {
			t.Errorf("%s in the bin %q", object, got)
		}
		code, body := f.do("POST", "candidate/recyclebin/undelete", fmt.Sprintf(`{"ids":["%s"]}`, id), false)
		if code != 200 {
			t.Fatal(code, body)
		}
		if got := stored(table, id); got != all {
			t.Errorf("%s after undelete %q", object, got)
		}
	}
}

// PersonHasOptedOutOfEmail is never blank, so like HasOptedOutOfEmail it has
// no field-level security (G80-29): a Standard User without a field grant
// reads false on a business account and sets it on a person account they own.
func TestPersonOptOutAccess(t *testing.T) {
	f, rt := personPlatform(t)
	std := sharingUser(t, f, "optout-std", "Standard User")
	business := mustCreate(t, f, std, "Account", map[string]any{"Name": "Acme"})
	// The other person mirrors keep field-level security, so an admin creates
	// the person account and gives it to the Standard User.
	person := mustCreate(t, f, f.user, "Account", map[string]any{"RecordTypeId": rt, "LastName": "Optout", "OwnerId": std})
	if err := updateAs(t, f, std, "Account", person, map[string]any{"PersonHasOptedOutOfEmail": true}); err != nil {
		t.Fatal(err)
	}
	res := queryAs(t, f, std, "SELECT Id,PersonHasOptedOutOfEmail FROM Account WHERE Id IN ('"+business+"','"+person+"')")
	got := map[string]any{}
	for _, r := range res.Records {
		got[r["Id"].(string)] = r["PersonHasOptedOutOfEmail"]
	}
	if got[business] != false || got[person] != true {
		t.Fatalf("opt-out read by a Standard User: %v", got)
	}
}
