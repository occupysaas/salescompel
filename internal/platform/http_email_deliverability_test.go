package platform

import "testing"

const deliverabilityPath = "candidate/emailDeliverability"

// storedLevel is the tenant's access level as the gate reads it.
func (f readFixture) storedLevel(tenant string) string {
	f.t.Helper()
	var level string
	if err := f.s.pool.QueryRow(f.t.Context(), "SELECT access_level FROM sc_flow.email_settings WHERE tenant_id=$1", tenant).Scan(&level); err != nil {
		f.t.Fatal(err)
	}
	return level
}

func TestEmailDeliverabilityRoundTrip(t *testing.T) {
	f := newWriteFixture(t)
	other := newWriteFixture(t)
	get := func() map[string]any {
		t.Helper()
		return lvRequest(t, f.readFixture, "GET", deliverabilityPath, nil, 200).(map[string]any)
	}
	check := func(got map[string]any, level string) {
		t.Helper()
		if len(got) != 2 || got["accessLevel"] != level || got["bounceMailbox"] != false {
			t.Fatalf("got %v, want %s", got, level)
		}
	}
	check(get(), "all")
	for _, level := range []string{"system", "none", "all", "system"} {
		check(lvRequest(t, f.readFixture, "PUT", deliverabilityPath, map[string]any{"accessLevel": level}, 200).(map[string]any), level)
		check(get(), level)
		if stored := f.storedLevel(f.tenant); stored != level {
			t.Fatalf("stored %q, want %q", stored, level)
		}
	}
	if level := f.storedLevel(other.tenant); level != "all" {
		t.Fatalf("another tenant's level is %q", level)
	}
}

// The answer says whether there is a bounce mailbox and nothing else about it.
func TestEmailDeliverabilityBounceMailbox(t *testing.T) {
	f := newWriteFixture(t)
	f.h = NewHandlerWithOptions(f.s, "", Options{BounceMailbox: true})
	got := lvRequest(t, f.readFixture, "GET", deliverabilityPath, nil, 200).(map[string]any)
	if len(got) != 2 || got["bounceMailbox"] != true {
		t.Fatalf("got %v", got)
	}
}

func TestEmailDeliverabilityRefusals(t *testing.T) {
	f := newWriteFixture(t)
	lvRequest(t, f.readFixture, "PUT", deliverabilityPath, map[string]any{"accessLevel": "system"}, 200)
	unchanged := func() {
		t.Helper()
		if level := f.storedLevel(f.tenant); level != "system" {
			t.Fatalf("level changed to %q", level)
		}
	}
	for _, body := range []string{
		`{"accessLevel":"open"}`, `{"accessLevel":"ALL"}`, `{"accessLevel":""}`, `{"accessLevel":null}`, `{"accessLevel":1}`, `{}`, `[]`, `null`, ``,
		`{"accessLevel":"all","bounceMailbox":true}`, `{"AccessLevel":"all"}`, `{"accessLevel":"all"} x`,
	} {
		w := bodyValidationRequest(t, f.h, "PUT", apiBase+deliverabilityPath, body, f.token)
		if w.Code != 400 {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
		unchanged()
	}
	lvRequest(t, f.readFixture, "POST", deliverabilityPath, map[string]any{"accessLevel": "all"}, 405)
	lvRequest(t, f.readFixture, "PUT", deliverabilityPath+"/x", map[string]any{"accessLevel": "all"}, 404)
	for _, profile := range []string{"Standard User", "Read Only"} {
		actor := f.newUser("deliverability-"+profile, profile)
		lvRequest(t, actor, "GET", deliverabilityPath, nil, 403)
		lvRequest(t, actor, "PUT", deliverabilityPath, map[string]any{"accessLevel": "all"}, 403)
	}
	viewer := flowViewUser(f, "deliverability-viewer", "Deliverability_Viewer", "PermissionsViewAllData")
	lvRequest(t, viewer, "GET", deliverabilityPath, nil, 403)
	lvRequest(t, viewer, "PUT", deliverabilityPath, map[string]any{"accessLevel": "all"}, 403)
	unchanged()
}

// A tenant without settings gets an error, never a level that isn't stored.
func TestEmailDeliverabilityWithoutSettings(t *testing.T) {
	f := newWriteFixture(t)
	if _, err := f.s.pool.Exec(t.Context(), "DELETE FROM sc_flow.email_settings WHERE tenant_id=$1", f.tenant); err != nil {
		t.Fatal(err)
	}
	lvRequest(t, f.readFixture, "GET", deliverabilityPath, nil, 500)
	lvRequest(t, f.readFixture, "PUT", deliverabilityPath, map[string]any{"accessLevel": "all"}, 500)
}

// Lowering the level through the endpoint stops the next send, and the web
// app is told not to offer it.
func TestEmailDeliverabilityStopsSending(t *testing.T) {
	f := newEmailFixture(t)
	for level, send := range map[string]bool{"none": false, "system": false, "all": true} {
		lvRequest(t, f.readFixture, "PUT", deliverabilityPath, map[string]any{"accessLevel": level}, 200)
		got := lvRequest(t, f.readFixture, "GET", "candidate/email/settings", nil, 200).(map[string]any)
		if len(got) != 2 || got["enabled"] != true || got["sendEmail"] != send {
			t.Errorf("%s: settings %v", level, got)
		}
		before := len(f.sink.Messages())
		e := f.send(f.user, basicEmail())
		if (e == nil) != send || len(f.sink.Messages())-before != map[bool]int{true: 1}[send] {
			t.Errorf("%s: %v, %d messages", level, e, len(f.sink.Messages())-before)
		}
	}
}
