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
		ignored   bool
	}{
		"untrusted remote ignores the header": {"203.0.113.7:5000", nil, []string{"198.51.100.1"}, "203.0.113.7", true},
		"remote outside the trusted range":    {"203.0.113.7:5000", loopbackProxy, []string{"198.51.100.1"}, "203.0.113.7", true},
		"mapped IPv4 remote":                  {"[::ffff:203.0.113.7]:5000", nil, nil, "203.0.113.7", false},
		"mapped IPv4 proxy":                   {"[::ffff:127.0.0.1]:5000", loopbackProxy, []string{"198.51.100.1"}, "198.51.100.1", false},
		"trusted entries are skipped":         {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.1, 127.0.0.1"}, "198.51.100.1", false},
		"a client's own entry loses":          {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.9, 198.51.100.1"}, "198.51.100.1", false},
		"header lines are joined":             {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.9", "198.51.100.1, 127.0.0.1"}, "198.51.100.1", false},
		"malformed entry":                     {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.1, nonsense"}, "127.0.0.1", false},
		"malformed entry left of the client":  {"127.0.0.1:5000", loopbackProxy, []string{"nonsense, 198.51.100.1"}, "198.51.100.1", false},
		"empty entry":                         {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.1,"}, "127.0.0.1", false},
		"no header":                           {"127.0.0.1:5000", loopbackProxy, nil, "127.0.0.1", false},
		"only trusted entries":                {"127.0.0.1:5000", loopbackProxy, []string{"127.0.0.2, 127.0.0.3"}, "127.0.0.1", false},
		"IPv6 is keyed by its /64":            {"[2001:db8:1:2:aaaa::1]:443", nil, nil, "2001:db8:1:2::/64", false},
		"forwarded IPv6":                      {"127.0.0.1:5000", loopbackProxy, []string{"2001:db8:1:2:bbbb::9"}, "2001:db8:1:2::/64", false},
		"forwarded mapped IPv4":               {"127.0.0.1:5000", loopbackProxy, []string{"::ffff:198.51.100.1"}, "198.51.100.1", false},
		"a zone does not make a new client":   {"[fe80::1%eth0]:443", nil, nil, "fe80::/64", false},
		"forwarded IPv4 with a port":          {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.1:5678"}, "198.51.100.1", false},
		"forwarded IPv6 with a port":          {"127.0.0.1:5000", loopbackProxy, []string{"[2001:db8:1:2:bbbb::9]:443"}, "2001:db8:1:2::/64", false},
		"trusted entry with a port":           {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.1, 127.0.0.1:80"}, "198.51.100.1", false},
		"a port without an address":           {"127.0.0.1:5000", loopbackProxy, []string{"198.51.100.1, :5678"}, "127.0.0.1", false},
		"brackets without a port":             {"127.0.0.1:5000", loopbackProxy, []string{"[2001:db8::1]"}, "127.0.0.1", false},
		"a zone beside a port":                {"127.0.0.1:5000", loopbackProxy, []string{"[fe80::1%eth0]:80"}, "fe80::/64", false},
		"mapped IPv4 beside a port":           {"127.0.0.1:5000", loopbackProxy, []string{"[::ffff:198.51.100.1]:80"}, "198.51.100.1", false},
		"brackets around IPv4":                {"127.0.0.1:5000", loopbackProxy, []string{"[198.51.100.1]:80"}, "127.0.0.1", false},
		"no usable remote address":            {"@", loopbackProxy, []string{"198.51.100.1"}, "@", false},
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
			if got, ignored := clientAddr(r, trusted); got != tc.want || ignored != tc.ignored {
				t.Fatalf("clientAddr = %q, %v, want %q, %v", got, ignored, tc.want, tc.ignored)
			}
		})
	}
}
