// Tests of the address policy, without network: every special-purpose block
// is refused in its IPv4, IPv6 and mapped forms and the cloud host address in
// its IPv4 and mapped forms, an allowlist opens exactly what it names, and a
// refusal or a parse error never repeats the address or the entry.
// Allowlisted test addresses come from a policy value; the refusal table
// itself is never changed.
package callout

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func TestAddressPolicy(t *testing.T) {
	t.Parallel()
	var p Policy
	refused := []string{
		"0.0.0.1", "10.0.0.1", "10.255.255.255", "100.64.0.1", "100.127.255.254", "127.0.0.1",
		"127.255.255.254", "169.254.169.254", "172.16.0.1", "172.31.255.255", "192.0.0.8",
		"192.0.2.1", "192.31.196.1", "192.52.193.1", "192.88.99.1", "192.168.1.1",
		"192.175.48.1", "198.18.0.1", "198.19.255.255", "198.51.100.1", "203.0.113.5",
		"224.0.0.1", "239.255.255.250", "240.0.0.1", "255.255.255.255", "0.0.0.0",
		"::", "::1", "::7f00:1", "::a00:1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
		"::ffff:169.254.169.254", "::ffff:0:0", "64:ff9b::a00:1", "64:ff9b::808:808",
		"64:ff9b:1::1", "100::1", "2001::1", "2001:0:4136:e378:8000:63bf:3fff:fdd2",
		"2001:db8::1", "2002:7f00:1::1", "2002:808:808::1", "2620:4f:8000::1", "3fff::1",
		"5f00::1", "4000::1", "fc00::1", "fd12:3456::1", "fe80::1", "fe80::1%eth0", "ff02::1",
		"168.63.129.16", "::ffff:168.63.129.16",
	}
	want := refusal(reasonSpecial).Error()
	for _, s := range refused {
		ip := netip.MustParseAddr(s)
		err := p.CheckAddr(ip, 443, false, false)
		var ce *Error
		if !errors.As(err, &ce) || ce.Kind != KindAddress {
			t.Errorf("%s: want an address refusal, got %v", s, err)
			continue
		}
		if err.Error() != want || strings.Contains(err.Error(), s) || strings.Contains(err.Error(), ip.Unmap().String()) {
			t.Errorf("%s: refusal text is not the fixed category phrase", s)
		}
	}
	for _, b := range append(append([]netip.Prefix(nil), specialBlocks...), cloudHostBlocks...) {
		for _, ip := range []netip.Addr{b.Addr(), lastAddr(b)} {
			if p.CheckAddr(ip, 443, false, false) == nil {
				t.Errorf("block %s: %s passed", b, ip)
			}
		}
	}
	public := []string{
		"8.8.8.8", "1.1.1.1", "93.184.215.14", "172.32.0.1", "100.128.0.1", "198.20.0.1",
		"::ffff:8.8.8.8", "2606:4700::1", "2a00:1450:4001::1", "2001:200::1",
		"168.63.129.15", "168.63.129.17",
	}
	for _, s := range public {
		if err := p.CheckAddr(netip.MustParseAddr(s), 443, false, false); err != nil {
			t.Errorf("%s: want allowed, got %v", s, err)
		}
	}
	// An allowlisted range opens only itself.
	allow, err := ParseAllow("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	if err := allow.CheckAddr(netip.MustParseAddr("::ffff:127.0.0.1"), 8443, false, true); err != nil {
		t.Errorf("allowlisted mapped loopback refused: %v", err)
	}
	if allow.CheckAddr(netip.MustParseAddr("127.0.0.2"), 443, false, false) == nil {
		t.Error("127.0.0.2 passed with only 127.0.0.1/32 allowlisted")
	}
	azure, err := ParseAllow("168.63.129.16")
	if err != nil {
		t.Fatal(err)
	}
	if err := azure.CheckAddr(netip.MustParseAddr("168.63.129.16"), 443, false, false); err != nil {
		t.Errorf("allowlisted Azure host address refused: %v", err)
	}
	if p.CheckAddr(netip.Addr{}, 443, true, false) == nil {
		t.Error("invalid address passed")
	}
}

func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 0x80 >> (i % 8)
	}
	ip, _ := netip.AddrFromSlice(b)
	return ip
}

func TestPortRule(t *testing.T) {
	t.Parallel()
	var p Policy
	public := netip.MustParseAddr("8.8.8.8")
	for _, port := range []int{80, 443, 1024, 8443, 65535} {
		if err := p.CheckAddr(public, port, false, false); err != nil {
			t.Errorf("port %d refused: %v", port, err)
		}
	}
	wantPort := refusal(reasonPort).Error()
	for _, port := range []int{0, 8, 22, 25, 1023, 65536, -1} {
		err := p.CheckAddr(public, port, false, false)
		if err == nil || err.Error() != wantPort {
			t.Errorf("port %d: want port refusal, got %v", port, err)
		}
	}
	err := p.CheckAddr(public, 80, false, true)
	if err == nil || err.Error() != refusal(reasonPlain).Error() {
		t.Errorf("plain http to a public address: want refusal, got %v", err)
	}
	// An allowlisted host (to a private address) or range opens plain http,
	// but never a port outside the rule.
	private := netip.MustParseAddr("10.0.0.1")
	if err := p.CheckAddr(private, 8443, true, true); err != nil {
		t.Errorf("allowlisted host refused: %v", err)
	}
	ranged, err := ParseAllow("10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	if err := ranged.CheckAddr(private, 80, false, true); err != nil {
		t.Errorf("allowlisted range refused: %v", err)
	}
	for _, port := range []int{0, 8, 22, 25, 1023} {
		if err := p.CheckAddr(private, port, true, false); err == nil || err.Error() != wantPort {
			t.Errorf("port %d passed for an allowlisted host", port)
		}
		if err := ranged.CheckAddr(private, port, false, false); err == nil || err.Error() != wantPort {
			t.Errorf("port %d passed for an allowlisted range", port)
		}
	}
}

func TestAllowlistExact(t *testing.T) {
	t.Parallel()
	p, err := ParseAllow(" A.Example.com. , 10.1.0.0/16 , 192.0.2.7,::ffff:198.51.100.0/120,2001:db8::/48 ")
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		s  string
		ok bool
	}
	hosts := []want{
		{"a.example.com", true}, {"A.EXAMPLE.COM", true}, {"a.example.com.", true},
		{"b.a.example.com", false}, {"example.com", false}, {"xa.example.com", false},
		{"a.example.com.evil", false}, {"a.example.co", false}, {"", false}, {"10.1.0.1", false},
	}
	for _, h := range hosts {
		if got := p.HostAllowed(h.s); got != h.ok {
			t.Errorf("HostAllowed(%q) = %v, want %v", h.s, got, h.ok)
		}
	}
	ranges := []want{
		{"10.1.2.3", true}, {"10.2.0.1", false}, {"192.0.2.7", true}, {"192.0.2.8", false},
		{"198.51.100.5", true}, {"198.51.101.5", false}, {"2001:db8:0:1::1", true}, {"2001:db8:1::1", false},
	}
	for _, a := range ranges {
		got := p.CheckAddr(netip.MustParseAddr(a.s), 8443, false, true) == nil
		if got != a.ok {
			t.Errorf("%s allowed = %v, want %v", a.s, got, a.ok)
		}
	}
	empty, err := ParseAllow("  ")
	if err != nil || empty.HostAllowed("a.example.com") || empty.hasNets() {
		t.Errorf("empty value: want an empty policy, got err %v", err)
	}
	bad := []string{
		"bad_marker.example", "-marker.example", "marker-.example", "marker..example",
		"10.0.0.0/33", "1.2.3", "fe80::1%marker", strings.Repeat("m", 64) + ".example",
		strings.Repeat("marker.", 37) + "example", "marker.example/24", "https://marker.example",
	}
	for _, entry := range bad {
		_, err := ParseAllow("ok.example, " + entry)
		if err == nil {
			t.Errorf("bad entry %d accepted", len(entry))
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, EnvAllow) || !strings.Contains(msg, "entry 2") {
			t.Errorf("error does not name the variable and position")
		}
		if strings.Contains(msg, "marker") || strings.Contains(msg, entry) {
			t.Errorf("error repeats the entry text: marker found")
		}
	}
	for _, v := range []string{"ok.example,", ",ok.example", "a.example,,b.example"} {
		if _, err := ParseAllow(v); err == nil || !strings.Contains(err.Error(), EnvAllow) {
			t.Errorf("empty entry accepted or error without the variable")
		}
	}
}

// An allowlisted host name opens public addresses and the private ranges
// (RFC 1918, RFC 6598, unique local), with plain http, but no other
// special-purpose address: loopback, link-local, the cloud host addresses
// and the metadata services inside the private ranges need an IP or CIDR
// entry.
func TestHostNameOpensOnlyPrivateRanges(t *testing.T) {
	t.Parallel()
	var p Policy
	for _, s := range []string{
		"8.8.8.8", "10.0.0.1", "10.255.255.255", "172.16.0.1", "172.31.255.254",
		"192.168.1.1", "100.64.0.1", "100.127.255.254", "fc00::1", "fd12:3456::1",
		"::ffff:10.1.2.3", "2606:4700::1111", "172.32.0.1", "100.128.0.1",
		"100.100.100.199", "100.100.100.201", "fd00:ec1::254", "fd00:ec3::1",
		"fd20:ce::253", "fd20:ce::255", "fd20:cf::254",
	} {
		ip := netip.MustParseAddr(s)
		if err := p.CheckAddr(ip, 80, true, true); err != nil {
			t.Errorf("allowlisted host to %s over http refused: %v", s, err)
		}
		if err := p.CheckAddr(ip, 443, true, false); err != nil {
			t.Errorf("allowlisted host to %s refused: %v", s, err)
		}
	}
	wantSpecial := refusal(reasonSpecial).Error()
	for _, s := range []string{
		"127.0.0.1", "127.8.9.10", "::1", "::ffff:127.0.0.1", "169.254.169.254",
		"fe80::1", "168.63.129.16", "::ffff:168.63.129.16", "0.0.0.0", "::",
		"192.0.2.1", "198.18.0.1", "224.0.0.1",
		"255.255.255.255", "64:ff9b::a00:1", "2002:a00:1::", "ff02::1",
		"::a00:1", "2001:0:a00:1::1", "fe80::1%eth0",
		"100.100.100.200", "::ffff:100.100.100.200", "fd00:ec2::254", "fd00:ec2::253",
		"fd00:ec2:ffff::1", "fd20:ce::254", "fd20:00ce:0:0:0:0:0:254",
	} {
		ip := netip.MustParseAddr(s)
		for _, plain := range []bool{false, true} {
			err := p.CheckAddr(ip, 443, true, plain)
			if err == nil || err.Error() != wantSpecial {
				t.Errorf("allowlisted host to %s (http %v): want special-purpose refusal, got %v", s, plain, err)
			}
		}
	}
	// An IP or CIDR entry still opens them.
	opened, err := ParseAllow("127.0.0.0/8,169.254.169.254,168.63.129.16,100.100.100.200,fd00:ec2::/32,fd20:ce::254")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"127.0.0.1", "169.254.169.254", "168.63.129.16", "100.100.100.200", "fd00:ec2::254", "fd20:ce::254"} {
		if err := opened.CheckAddr(netip.MustParseAddr(s), 80, true, true); err != nil {
			t.Errorf("range entry for %s refused: %v", s, err)
		}
	}
}
