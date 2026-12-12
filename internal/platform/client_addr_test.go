package platform

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientAddr(t *testing.T) {
	loopbackProxy := []string{"127.0.0.0/8"}
	for name, tc := range map[string]struct {
		remote    string
		trusted   []string
		forwarded []string
		want      string
	}{
		"untrusted remote ignores the header": {"203.0.113.7:5000", nil, []string{"198.51.100.1"}, "203.0.113.7"},
		"remote outside the trusted range":    {"203.0.113.7:5000", loopbackProxy, []string{"198.51.100.1"}, "203.0.113.7"},
		"mapped IPv4 remote":                  {"[::ffff:203.0.113.7]:5000", nil, nil, "203.0.113.7"},
		"mapped IPv4 proxy":                   {"[::ffff:127.0.0.1]:5000", loopbackProxy, []string{"198.51.100.1"}, "198.51.100.1"},
		"trusted entries are skipped":         {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.1, 127.0.0.1"}, "198.51.100.1"},
		"a client's own entry loses":          {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.9, 198.51.100.1"}, "198.51.100.1"},
		"header lines are joined":             {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.9", "198.51.100.1, 127.0.0.1"}, "198.51.100.1"},
		"malformed entry":                     {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.1, nonsense"}, "127.0.0.1"},
		"malformed entry left of the client":  {"127.0.0.1:5000", loopbackProxy, []string{"nonsense, 198.51.100.1"}, "198.51.100.1"},
		"empty entry":                         {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.1,"}, "127.0.0.1"},
		"no header":                           {"127.0.0.1:5000", loopbackProxy, nil, "127.0.0.1"},
		"only trusted entries":                {"127.0.0.1:5000", loopbackProxy, []string{"127.0.0.2, 127.0.0.3"}, "127.0.0.1"},
		"IPv6 is keyed by its /64":            {"[2001:db8:1:2:aaaa::1]:443", nil, nil, "2001:db8:1:2::/64"},
		"forwarded IPv6":                      {"127.0.0.1:5000", loopbackProxy, []string{"2001:db8:1:2:bbbb::9"}, "2001:db8:1:2::/64"},
		"forwarded mapped IPv4":               {"127.0.0.1:5000", loopbackProxy, []string{"::ffff:198.51.100.1"}, "198.51.100.1"},
		"a zone does not make a new client":   {"[fe80::1%eth0]:443", nil, nil, "fe80::/64"},
		"no usable remote address":            {"@", loopbackProxy, []string{"198.51.100.1"}, "@"},
	} {
		t.Run(name, func(t *testing.T) {
			var trusted []netip.Prefix
			for _, p := range tc.trusted {
				trusted = append(trusted, netip.MustParsePrefix(p))
			}
			r := httptest.NewRequest("POST", "/services/oauth2/token", nil)
			r.RemoteAddr = tc.remote
			for _, line := range tc.forwarded {
				r.Header.Add("X-Forwarded-For", line)
			}
			if got := clientAddr(r, trusted); got != tc.want {
				t.Fatalf("clientAddr = %q, want %q", got, tc.want)
			}
		})
	}
}
