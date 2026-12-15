package platform

import "testing"

func TestEmailSettingsEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sink    bool
		profile string
		enabled bool
		send    bool
	}{
		{"on, may send", true, "System Administrator", true, true},
		{"on, may not send", true, "Read Only", true, false},
		{"off, may send", false, "System Administrator", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWriteFixture(t)
			if tc.sink {
				f = withSink(t, f).writeFixture
			}
			actor := f.readFixture
			if tc.profile != "System Administrator" {
				actor = f.newUser("email-settings-"+tc.profile, tc.profile)
			}
			got := lvRequest(t, actor, "GET", "candidate/email/settings", nil, 200).(map[string]any)
			if len(got) != 2 || got["enabled"] != tc.enabled || got["sendEmail"] != tc.send {
				t.Fatalf("got %v", got)
			}
			lvRequest(t, actor, "POST", "candidate/email/settings", nil, 405)
		})
	}
}
