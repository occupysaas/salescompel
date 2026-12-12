package main

import (
	"strings"
	"testing"
)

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
