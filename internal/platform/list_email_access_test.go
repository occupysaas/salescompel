package platform

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"salescompel/internal/recordid"
)

// TestListEmailHiddenRecipient: a record the sender can't read, another
// tenant's and a random ID give the same reason (D80-17), whatever the hidden
// record's opt-out, bounce or address.
func TestListEmailHiddenRecipient(t *testing.T) {
	f := newListFixture(t)
	setOWD(t, f.writeFixture, "Contact", "None")
	sender := f.newUser("list-hidden", "Standard User")
	own := f.created("Contact", `{"LastName":"Own","Email":"own@example.com","OwnerId":"`+sender.user+`"}`)
	private := f.created("Contact", `{"LastName":"Private","Email":"private@example.com","HasOptedOutOfEmail":true,"EmailBouncedDate":"2026-12-01T00:00:00.000+0000"}`)
	blank := f.created("Contact", `{"LastName":"Blank"}`)
	other := newWriteFixture(t)
	foreign := other.created("Contact", `{"LastName":"Foreign","Email":"foreign@example.com"}`)
	random := testID("003")
	got := reasons(t, f.post(sender, listBody("hidden-0001", "Contact", f.tpl, own, private, blank, foreign, random), 201))
	want := map[string]string{own: "pending/", private: "skipped/not-found", blank: "skipped/not-found", foreign: "skipped/not-found", random: "skipped/not-found"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("recipients %v, want %v", got, want)
	}
	f.wantStored(1, 5, 1)
	if n := other.setupCount("SELECT count(*)::int FROM sc_flow.list_email_recipients WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("the other tenant has %d recipient rows", n)
	}
}

// A sender without read access to the object finds nobody.
func TestListEmailNoObjectRead(t *testing.T) {
	f := newListFixture(t)
	sender := f.newUser("list-no-read", "Standard User")
	own := f.created("Contact", `{"LastName":"Own","Email":"own@example.com","OwnerId":"`+sender.user+`"}`)
	setProfileObject(t, f.writeFixture, "Contact", "permissions_read=false,permissions_create=false,permissions_edit=false,permissions_delete=false,permissions_view_all_records=false,permissions_modify_all_records=false")
	got := reasons(t, f.post(sender, listBody("noread-001", "Contact", f.tpl, own), 201))
	if got[own] != "skipped/not-found" || len(got) != 1 {
		t.Fatalf("recipients %v", got)
	}
	f.wantStored(1, 1, 0)
}

// A sender who can't read Email gets no-address for a person they can read.
func TestListEmailHiddenAddress(t *testing.T) {
	f := newListFixture(t)
	hideStandardField(t, f.writeFixture, "Contact.Email")
	sender := f.newUser("list-no-email", "Standard User")
	own := f.created("Contact", `{"LastName":"Own","Email":"own@example.com","OwnerId":"`+sender.user+`"}`)
	if got := reasons(t, f.post(sender, listBody("noemail-01", "Contact", f.tpl, own), 201)); got[own] != "skipped/no-address" {
		t.Fatalf("recipients %v", got)
	}
	f.wantStored(1, 1, 0)
}

// TestListEmailHiddenBounce: a bounce in a field hidden from the sender is
// honoured and not named.
func TestListEmailHiddenBounce(t *testing.T) {
	f := newListFixture(t)
	hideStandardField(t, f.writeFixture, "Contact.EmailBouncedDate")
	sender := f.newUser("list-bounce", "Standard User")
	bounced := f.created("Contact", `{"LastName":"Bounced","Email":"b@example.com","EmailBouncedDate":"2026-12-01T00:00:00.000+0000","OwnerId":"`+sender.user+`"}`)
	out := f.created("Contact", `{"LastName":"Out","Email":"o@example.com","HasOptedOutOfEmail":true,"OwnerId":"`+sender.user+`"}`)
	good := f.created("Contact", `{"LastName":"Good","Email":"g@example.com","OwnerId":"`+sender.user+`"}`)
	got := reasons(t, f.post(sender, listBody("bounce-0001", "Contact", f.tpl, bounced, out, good), 201))
	// An opt-out can't be hidden by field (G80-23).
	want := map[string]string{bounced: "skipped/not-eligible", out: "skipped/opted-out", good: "pending/"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("hidden: %v, want %v", got, want)
	}
	// The administrator reads the field and gets the reason.
	if got := reasons(t, f.post(f.readFixture, listBody("bounce-0002", "Contact", f.tpl, bounced), 201)); got[bounced] != "skipped/bounced" {
		t.Fatalf("visible: %v", got)
	}
	f.wantStored(2, 4, 1)
}

// A template the sender can't read is refused like a missing one.
func TestListEmailHiddenTemplate(t *testing.T) {
	f := newListFixture(t)
	templates, _ := seedEmailTemplates(t, f.readFixture)
	sender := f.newUser("list-template", "Standard User")
	own := f.created("Contact", `{"LastName":"Own","Email":"own@example.com","OwnerId":"`+sender.user+`"}`)
	wantListError(t, f.post(sender, listBody("template-1", "Contact", templates["Hidden"], own), 400), "INVALID_INPUT")
	f.wantStored(0, 0, 0)
	f.post(sender, listBody("template-2", "Contact", templates["Public"], own), 201)
	f.wantStored(1, 1, 1)
}

// rawListPost posts body as fx without encoding it.
func rawListPost(t *testing.T, fx readFixture, body string, status int) any {
	t.Helper()
	w := bodyValidationRequest(t, fx.h, "POST", apiBase+listEmailsPath, body, fx.token)
	var out any
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("%d %s, want %d", w.Code, w.Body.String(), status)
	}
	return out
}

// The email switch, the access level and the Send Email permission come before
// the body, in that order, and nothing is stored.
func TestListEmailRefusals(t *testing.T) {
	f := newListFixture(t)
	contact := f.created("Contact", `{"LastName":"A","Email":"a@example.com"}`)
	good := listBody("refused-01", "Contact", f.tpl, contact)
	bad := map[string]any{"requestId": "x"}
	readOnly := f.newUser("list-readonly", "Read Only")
	for _, body := range []map[string]any{good, bad} {
		wantListError(t, f.post(readOnly, body, 403), "INSUFFICIENT_ACCESS")
	}
	wantListError(t, rawListPost(t, readOnly, "{not json", 403), "INSUFFICIENT_ACCESS")
	wantListError(t, rawListPost(t, f.readFixture, "{not json", 400), "JSON_PARSER_ERROR")
	f.sqlAs("UPDATE sc_flow.email_settings SET access_level='system' WHERE tenant_id=$1", f.tenant)
	for _, fx := range []readFixture{f.readFixture, readOnly} {
		for _, body := range []map[string]any{good, bad} {
			wantListError(t, f.post(fx, body, 403), "NO_MASS_MAIL_PERMISSION")
		}
	}
	f.sqlAs("UPDATE sc_flow.email_settings SET access_level='all' WHERE tenant_id=$1", f.tenant)
	off := f.readFixture
	off.h = NewHandlerWithOptions(f.s, "", Options{Now: func() time.Time { return listDay }})
	wantListError(t, f.post(off, good, 400), "UNKNOWN_EXCEPTION")
	f.wantStored(0, 0, 0)
	f.post(f.readFixture, good, 201)
	f.wantStored(1, 1, 1)
}

// A list is visible to its sender and to View All Data or Modify All Data;
// anyone else, a foreign and an unknown ID get 404 (D80-21).
func TestListEmailVisibility(t *testing.T) {
	f := newListFixture(t)
	owner := f.newUser("list-owner", "Standard User")
	stranger := f.newUser("list-stranger", "Standard User")
	viewAll := flowViewUser(f.writeFixture, "list-view-all", "List_View_All", "PermissionsViewAllData")
	modifyAll := flowViewUser(f.writeFixture, "list-modify-all", "List_Modify_All", "PermissionsModifyAllData")
	contact := f.created("Contact", `{"LastName":"A","Email":"a@example.com","OwnerId":"`+owner.user+`"}`)
	id := f.post(owner, listBody("visible-01", "Contact", f.tpl, contact), 201).(map[string]any)["id"].(string)
	path := listEmailsPath + "/" + id
	readers := map[string]readFixture{"sender": owner, "View All Data": viewAll, "Modify All Data": modifyAll, "administrator": f.readFixture}
	for name, fx := range readers {
		// The 15-character ID names the same list.
		for _, p := range []string{path, listEmailsPath + "/" + id[:15]} {
			view := lvRequest(t, fx, "GET", p, nil, 200)
			noAddress(t, view)
			if got := reasons(t, view); got[contact] != "pending/" || len(got) != 1 || view.(map[string]any)["id"] != id {
				t.Fatalf("%s %s: %v", name, p, view)
			}
		}
		list := lvRequest(t, fx, "GET", listEmailsPath, nil, 200).([]any)
		if len(list) != 1 || list[0].(map[string]any)["id"] != id || list[0].(map[string]any)["recipients"] != nil {
			t.Fatalf("%s overview: %v", name, list)
		}
	}
	lvRequest(t, stranger, "GET", path, nil, 404)
	lvRequest(t, stranger, "GET", listEmailsPath+"/"+id[:15], nil, 404)
	if list := lvRequest(t, stranger, "GET", listEmailsPath, nil, 200).([]any); len(list) != 0 {
		t.Fatalf("stranger overview: %v", list)
	}
	other := newWriteFixture(t)
	lvRequest(t, other.readFixture, "GET", "candidate/listEmails/"+id, nil, 404)
	lvRequest(t, f.readFixture, "GET", listEmailsPath+"/"+testID(listEmailPrefix), nil, 404)
	lvRequest(t, f.readFixture, "GET", listEmailsPath+"/"+id[:17], nil, 404)
	lvRequest(t, f.readFixture, "GET", listEmailsPath+"/"+contact, nil, 404)
	lvRequest(t, f.readFixture, "GET", path+"/x", nil, 404)
	lvRequest(t, f.readFixture, "PUT", path, map[string]any{}, 405)
	lvRequest(t, f.readFixture, "DELETE", listEmailsPath, nil, 405)
}

// Of 51 lists the overview shows the newest 50; the oldest is read by ID.
func TestListEmailOverview(t *testing.T) {
	f := newListFixture(t)
	ids := make([]string, 51)
	for i := range ids {
		base := fmt.Sprintf("%s%012d", listEmailPrefix, i+1)
		ids[i] = base + recordid.Checksum(base)
	}
	f.sqlAs(`INSERT INTO sc_flow.list_emails(tenant_id,id,created_by,request_id,request_hash,object,template_id,charged_day,created_at)
		SELECT $1,u.id,$2,'overview-'||u.n,sha256(u.n::text::bytea),'Contact',$3,'2026-12-14',$4::timestamptz+u.n*interval '1 minute'
		FROM unnest($5::text[]) WITH ORDINALITY AS u(id,n)`, f.tenant, f.user, f.tpl, listDay, ids)
	list := lvRequest(t, f.readFixture, "GET", listEmailsPath, nil, 200).([]any)
	if len(list) != 50 || list[0].(map[string]any)["requestId"] != "overview-51" || list[49].(map[string]any)["requestId"] != "overview-2" {
		t.Fatalf("%d lists, first %v, last %v", len(list), list[0], list[len(list)-1])
	}
	oldest := lvRequest(t, f.readFixture, "GET", listEmailsPath+"/"+ids[0][:15], nil, 200).(map[string]any)
	if oldest["id"] != ids[0] || oldest["requestId"] != "overview-1" || oldest["status"] != "Sent" || len(oldest["recipients"].([]any)) != 0 {
		t.Fatalf("oldest %v", oldest)
	}
}

func TestListRequiresLoggingPermissions(t *testing.T) {
	for _, object := range []string{"Task", "EmailMessage"} {
		t.Run(object, func(t *testing.T) {
			f := newListFixture(t)
			sender := f.newUser("list-no-create", "Standard User")
			contact := f.created("Contact", `{"LastName":"A","Email":"a@example.com"}`)
			setProfileObject(t, f.writeFixture, object, "permissions_create=false")
			wantListError(t, f.post(sender, listBody("no-create-1", "Contact", f.tpl, contact), 403), "INSUFFICIENT_ACCESS")
			f.wantStored(0, 0, 0)
		})
	}
}
