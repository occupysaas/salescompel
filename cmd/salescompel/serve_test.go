package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/url"
	"os"
	"salescompel/internal/callout"
	"salescompel/internal/credkeys"
	"salescompel/internal/mail"
	"salescompel/internal/migration"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// recordedWorker records what serve gives a flow worker.
type recordedWorker struct {
	keys   *credkeys.Ring
	client *callout.Client
	mailer mail.Sender
}

func (w *recordedWorker) SetCredentialKeys(k *credkeys.Ring) { w.keys = k }
func (w *recordedWorker) SetCalloutClient(c *callout.Client) { w.client = c }
func (w *recordedWorker) SetMailer(m mail.Sender)            { w.mailer = m }

// equipFlowWorker gives the worker the key ring and the very client it is
// passed; serve passes the one client it gives the request store, so both
// share one in-flight limit (D105-11, D105-12).
func TestServeSchedulerWorkerSharesClient(t *testing.T) {
	keys, err := credkeys.Parse("k1:"+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), "TEST_KEYS")
	if err != nil {
		t.Fatal(err)
	}
	client, err := callout.NewClient(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	var w recordedWorker
	equipFlowWorker(&w, keys, client, mail.Disabled{})
	if w.keys != keys || w.client != client || w.mailer == nil {
		t.Fatalf("worker got keys %v, client %v, a mailer %v; want the process's", w.keys == keys, w.client == client, w.mailer != nil)
	}
}

// runtimeLogins returns the records and the identity login of the test database.
func runtimeLogins(t *testing.T, dsn string) (records, identity string) {
	t.Helper()
	records, identity = os.Getenv("TEST_RECORDS_URL"), os.Getenv("TEST_IDENTITY_URL")
	if records == "" || identity == "" {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.User("sc_records_login")
		records = u.String()
		u.User = url.User("sc_identity_login")
		identity = u.String()
	}
	return records, identity
}

// The scheduler worker opens on DATABASE_URL and AUTH_DATABASE_URL and
// refuses to start without the second or with one login for both.
func TestServeSchedulerWorkerLogins(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("TEST_DATABASE_URL required")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = migration.Up(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	records, identity := runtimeLogins(t, dsn)
	client, err := callout.NewClient(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", records)
	t.Setenv("AUTH_DATABASE_URL", identity)
	ws, err := openSchedulerWorker(t.Context(), 1, nil, client, mail.Disabled{})
	if err != nil {
		t.Fatal(err)
	}
	ws.Close()
	t.Setenv("AUTH_DATABASE_URL", "")
	if ws, err = openSchedulerWorker(t.Context(), 1, nil, client, mail.Disabled{}); ws != nil || err == nil || !strings.Contains(err.Error(), "AUTH_DATABASE_URL") {
		t.Fatalf("no identity URL: %v %v", ws != nil, err)
	}
	t.Setenv("AUTH_DATABASE_URL", records)
	if ws, err = openSchedulerWorker(t.Context(), 1, nil, client, mail.Disabled{}); ws != nil || err == nil {
		t.Fatalf("one login for both: %v %v", ws != nil, err)
	}
}

func TestServeAuthThrottleFlags(t *testing.T) {
	f, err := parseServeFlags(nil)
	if err != nil || f.authRate != 300 || f.authBurst != 100 || f.authLimiter == nil || len(f.trustedProxies) != 0 {
		t.Fatalf("defaults: %+v %v", f, err)
	}
	if f, err = parseServeFlags([]string{"--auth-rate=0"}); err != nil || f.authLimiter != nil {
		t.Fatalf("--auth-rate=0: %+v %v", f, err)
	}
	f, err = parseServeFlags([]string{"--auth-rate=1", "--auth-burst=2", "--trusted-proxy=127.0.0.0/8", "--trusted-proxy", "2001:db8::/32"})
	if err != nil || len(f.trustedProxies) != 2 || f.trustedProxies[0].String() != "127.0.0.0/8" || f.trustedProxies[1].String() != "2001:db8::/32" {
		t.Fatalf("set flags: %+v %v", f, err)
	}
	for _, want := range []bool{true, true, false} {
		if ok, _ := f.authLimiter.Allow("a"); ok != want {
			t.Fatalf("burst of 2: got %v, want %v", ok, want)
		}
	}
	if _, err = parseServeFlags([]string{"--auth-rate=1000000", "--auth-burst=1000000"}); err != nil {
		t.Fatalf("largest values: %v", err)
	}
	if _, err = parseServeFlags([]string{"--auth-rate=1", "--auth-burst=1000000"}); err != nil {
		t.Fatalf("slowest rate, largest burst: %v", err)
	}
	for arg, want := range map[string]string{
		"--auth-rate=-1":                   "auth-rate must be",
		"--auth-rate=1000001":              "auth-rate must be",
		"--auth-burst=-1":                  "auth-burst must be",
		"--auth-burst=0":                   "auth-burst must be",
		"--auth-burst=1000001":             "auth-burst must be",
		"--trusted-proxy=0.0.0.0/0":        "must be a CIDR",
		"--trusted-proxy=::/0":             "must be a CIDR",
		"--trusted-proxy=127.0.0.1":        "must be a CIDR",
		"--trusted-proxy=nonsense":         "must be a CIDR",
		"--trusted-proxy=10.0.0.0/33":      "must be a CIDR",
		"--trusted-proxy=::ffff:a00:0/104": "must be a CIDR",
	} {
		if _, err := parseServeFlags([]string{arg}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", arg, err)
		}
	}
}

func TestServeProxyHint(t *testing.T) {
	const public = "https://crm.example.com"
	for name, tc := range map[string]struct {
		args []string
		url  string
		want bool
	}{
		"loopback behind a public URL": {nil, public, true},
		"proxy named":                  {[]string{"--trusted-proxy=127.0.0.1/32"}, public, false},
		"throttle off":                 {[]string{"--auth-rate=0"}, public, false},
		"local use":                    {nil, "http://localhost:8080", false},
		"direct listener":              {[]string{"--addr=0.0.0.0:443"}, public, false},
	} {
		f, err := parseServeFlags(tc.args)
		if err != nil {
			t.Fatal(name, err)
		}
		if got := f.proxyHint(tc.url); (got != "") != tc.want {
			t.Errorf("%s: hint %q", name, got)
		}
	}
}

func TestServeUserThrottleFlags(t *testing.T) {
	f, err := parseServeFlags(nil)
	if err != nil || f.userRate != 50 || f.userBurst != 100 || f.userLimiter == nil {
		t.Fatalf("defaults: %+v %v", f, err)
	}
	if f, err = parseServeFlags([]string{"--user-rate=0"}); err != nil || f.userLimiter != nil || f.authLimiter == nil {
		t.Fatalf("--user-rate=0: %+v %v", f, err)
	}
	for arg, want := range map[string]string{
		"--user-rate=-1":       "user-rate must be",
		"--user-rate=1000001":  "user-rate must be",
		"--user-burst=0":       "user-burst must be",
		"--user-burst=1000001": "user-burst must be",
	} {
		if _, err := parseServeFlags([]string{arg}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", arg, err)
		}
	}
	if _, err := parseServeFlags([]string{"--user-rate=1000000", "--user-burst=1000000"}); err != nil {
		t.Errorf("largest values: %v", err)
	}
}

// Each throttle counts in its own unit and with its own burst, and both
// reach the handler.
func TestServeThrottlesReachTheHandler(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	throttleClock = func() time.Time { return at }
	t.Cleanup(func() { throttleClock = time.Now })
	f, err := parseServeFlags([]string{"--auth-rate=1", "--auth-burst=2", "--user-rate=1", "--user-burst=3", "--trusted-proxy=10.0.0.5/32", "--access-token-ttl=1h"})
	if err != nil {
		t.Fatal(err)
	}
	o := f.options("https://crm.example.com")
	if o.PublicURL != "https://crm.example.com" || o.AccessTokenTTL != time.Hour || len(o.TrustedProxies) != 1 || o.TrustedProxies[0].String() != "10.0.0.5/32" {
		t.Fatalf("options: %+v", o)
	}
	for range 2 {
		if ok, _ := o.AuthLimiter.Allow("a"); !ok {
			t.Fatal("address throttle refused within its burst")
		}
	}
	if ok, wait := o.AuthLimiter.Allow("a"); ok || wait != time.Minute {
		t.Fatalf("address throttle: %v %v", ok, wait)
	}
	for range 3 {
		if ok, _ := o.UserLimiter.Allow("a"); !ok {
			t.Fatal("user throttle refused within its burst")
		}
	}
	if ok, wait := o.UserLimiter.Allow("a"); ok || wait != time.Second {
		t.Fatalf("user throttle: %v %v", ok, wait)
	}
}

func TestServeEmailOffByDefault(t *testing.T) {
	sender, line, err := emailFromEnv(func(string) string { return "" })
	if err != nil || sender.Enabled() || line != "email: off" {
		t.Fatalf("%v %q %v", sender, line, err)
	}
}

func TestServeEmailOnLineHidesTheSetting(t *testing.T) {
	env := map[string]string{"SALESCOMPEL_SMTP_URL": "smtp://user:secret@mail.example.com:2525", "SALESCOMPEL_SMTP_PASSWORD": "pw-secret", "SALESCOMPEL_SMTP_ENVELOPE_FROM": "bounce@example.com"}
	sender, line, err := emailFromEnv(func(k string) string { return env[k] })
	if err != nil || !sender.Enabled() || line != "email: on (SMTP)" {
		t.Fatalf("%v %q %v", sender, line, err)
	}
}

func TestServeBadSMTPURLFails(t *testing.T) {
	t.Setenv("SALESCOMPEL_SMTP_URL", "http://user:hunter2@host.invalid/x")
	err := serve(nil, []string{"--assets="}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "SALESCOMPEL_SMTP_URL") || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "host.invalid") {
		t.Fatalf("error: %v", err)
	}
}

// A malformed credential key list or callout allowlist stops the start
// before the store is used, naming the variable but not its value (Plan 104).
func TestServeBadCredentialSettingsFail(t *testing.T) {
	t.Run("keys", func(t *testing.T) {
		t.Setenv("SALESCOMPEL_CREDENTIAL_KEYS", "bad")
		err := serve(nil, []string{"--assets="}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "SALESCOMPEL_CREDENTIAL_KEYS") || strings.Contains(err.Error(), "bad") {
			t.Fatalf("error names the variable: %v; holds the value: %v", err != nil && strings.Contains(err.Error(), "SALESCOMPEL_CREDENTIAL_KEYS"),
				err != nil && strings.Contains(err.Error(), "bad"))
		}
	})
	t.Run("allowlist", func(t *testing.T) {
		t.Setenv("SALESCOMPEL_CALLOUT_ALLOW", "not_a_host!")
		err := serve(nil, []string{"--assets="}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "SALESCOMPEL_CALLOUT_ALLOW") || strings.Contains(err.Error(), "not_a_host!") {
			t.Fatalf("error: %v", err)
		}
	})
}

// The settings stop the start unless email is on.
func TestServeBounceConfig(t *testing.T) {
	env := map[string]string{
		"SALESCOMPEL_BOUNCE_ADDRESS": "bounces@example.com", "SALESCOMPEL_BOUNCE_MAILBOX_URL": "pop3s://box@mail.example.com", "SALESCOMPEL_BOUNCE_MAILBOX_PASSWORD": "hunter2",
	}
	getenv := func(k string) string { return env[k] }
	base, mailbox, err := bouncesFromEnv(getenv, mail.Disabled{})
	if err == nil || base.Set() || mailbox != nil || !strings.Contains(err.Error(), "SALESCOMPEL_SMTP_URL") {
		t.Fatalf("email off: %v", err)
	}
	env["SALESCOMPEL_SMTP_URL"] = "smtp://mail.example.com"
	sender, _, err := emailFromEnv(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if base, mailbox, err = bouncesFromEnv(getenv, sender); err != nil || !base.Set() || mailbox == nil {
		t.Fatalf("email on: %v", err)
	}
	if base, mailbox, err = bouncesFromEnv(func(string) string { return "" }, mail.Disabled{}); err != nil || base.Set() || mailbox != nil {
		t.Fatalf("no settings: %v", err)
	}
	t.Setenv("SALESCOMPEL_BOUNCE_ADDRESS", "hunter2 at example")
	t.Setenv("SALESCOMPEL_BOUNCE_MAILBOX_URL", "pop3://x@y.invalid")
	if err = serve(nil, []string{"--assets="}, io.Discard); err == nil || !strings.Contains(err.Error(), "SALESCOMPEL_BOUNCE_ADDRESS") || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error: %v", err)
	}
}
