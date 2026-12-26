package callout

import (
	"fmt"
	"net/netip"
	"strings"
)

// EnvAllow names the variable that lists the host names and CIDR ranges the
// operator opens to callouts, comma-separated.
const EnvAllow = "SALESCOMPEL_CALLOUT_ALLOW"

// Policy decides which addresses a callout may reach. The zero value opens
// nothing beyond public addresses.
type Policy struct {
	hosts map[string]struct{}
	nets  []netip.Prefix
}

// ParseAllow parses the value of EnvAllow. An entry is a CIDR range, an IP
// address (a single-address range) or a host name, which is matched exactly
// after lower-casing and removing one trailing dot. An error names the
// variable and the entry's position, never the entry's text.
func ParseAllow(value string) (Policy, error) {
	var p Policy
	if strings.TrimSpace(value) == "" {
		return p, nil
	}
	for i, raw := range strings.Split(value, ",") {
		entry := strings.TrimSpace(raw)
		if !p.add(entry) {
			return Policy{}, fmt.Errorf("%s: entry %d is not a host name, IP address or CIDR range", EnvAllow, i+1)
		}
	}
	return p, nil
}

func (p *Policy) add(entry string) bool {
	if entry == "" {
		return false
	}
	if strings.Contains(entry, "/") {
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return false
		}
		p.nets = append(p.nets, unmapPrefix(prefix.Masked()))
		return true
	}
	if strings.ContainsAny(entry, ":%") || looksLikeIPv4(entry) {
		ip, err := netip.ParseAddr(entry)
		if err != nil || ip.Zone() != "" {
			return false
		}
		ip = ip.Unmap()
		p.nets = append(p.nets, netip.PrefixFrom(ip, ip.BitLen()))
		return true
	}
	name, ok := normalHost(entry)
	if !ok {
		return false
	}
	if p.hosts == nil {
		p.hosts = map[string]struct{}{}
	}
	p.hosts[name] = struct{}{}
	return true
}

// looksLikeIPv4 reports whether s has only digits and dots, so that it is
// parsed as an address and never accepted as a host name.
func looksLikeIPv4(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

// unmapPrefix turns an IPv4-mapped IPv6 range into its IPv4 range, since
// addresses are unmapped before they are compared.
func unmapPrefix(p netip.Prefix) netip.Prefix {
	if p.Addr().Is4In6() && p.Bits() >= 96 {
		return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
	}
	return p
}

// normalHost lower-cases a host name, removes one trailing dot and checks
// that it is a valid DNS name.
func normalHost(host string) (string, bool) {
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	if name == "" || len(name) > 253 {
		return "", false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return "", false
			}
		}
	}
	return name, true
}

// HostAllowed reports whether host is an allowlisted host name. The match is
// exact: an entry never opens its subdomains.
func (p Policy) HostAllowed(host string) bool {
	if len(p.hosts) == 0 {
		return false
	}
	name, ok := normalHost(host)
	if !ok {
		return false
	}
	_, found := p.hosts[name]
	return found
}

// inNets reports whether ip lies in an allowlisted range.
func (p Policy) inNets(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	for _, n := range p.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// hasNets reports whether any CIDR range is allowlisted.
func (p Policy) hasNets() bool { return len(p.nets) > 0 }

// CheckAddr decides whether a connection to ip and port may be opened.
// hostAllowed tells whether the host name of the dial was allowlisted;
// plainHTTP tells whether the request is unencrypted http. The port must be
// 80, 443 or 1024 to 65535 for every target, allowlisted or not. An
// allowlisted range (or IP address) then opens any address in it, and plain
// http. An allowlisted host name opens plain http, but only to a public
// address or one in the private ranges of nameBlocks: loopback, link-local
// (most cloud metadata services), Azure's host address and every other
// special-purpose block still need an explicit range, so that a name whose
// DNS answer changes cannot reach them. The three cloud metadata services of
// metadataBlocks inside the private ranges are refused to it as well; the
// rest of the private ranges stays open to it, other metadata services and
// the server's own private addresses included. Otherwise the address must be
// public and the request https. A refusal is an *Error of kind address that
// names only its category.
func (p Policy) CheckAddr(ip netip.Addr, port int, hostAllowed bool, plainHTTP bool) error {
	ip = ip.Unmap().WithZone("")
	if !ip.IsValid() {
		return refusal(reasonSpecial)
	}
	if port < 1 || port > 65535 || (port != 443 && port != 80 && port < 1024) {
		return refusal(reasonPort)
	}
	if p.inNets(ip) {
		return nil
	}
	if hostAllowed {
		if inPrefixes(metadataBlocks, ip) {
			return refusal(reasonSpecial)
		}
		if publicAddr(ip) || inPrefixes(nameBlocks, ip) {
			return nil
		}
		return refusal(reasonSpecial)
	}
	if plainHTTP {
		return refusal(reasonPlain)
	}
	if !publicAddr(ip) {
		return refusal(reasonSpecial)
	}
	return nil
}

// publicAddr reports whether ip (already unmapped) is global unicast and
// outside every special-purpose block and every cloud host address.
func publicAddr(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() {
		return false
	}
	if ip.Is6() && !globalUnicast6.Contains(ip) {
		return false
	}
	for _, b := range specialBlocks {
		if b.Contains(ip) {
			return false
		}
	}
	for _, b := range cloudHostBlocks {
		if b.Contains(ip) {
			return false
		}
	}
	return true
}

// nameBlocks are the private ranges that an allowlisted host name may
// resolve to: RFC 1918, the shared address space of RFC 6598 and IPv6
// unique local addresses. Any other special-purpose address needs an IP or
// CIDR entry.
var nameBlocks = mustPrefixes(
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"100.64.0.0/10",
	"fc00::/7",
)

// metadataBlocks are cloud metadata services that lie inside nameBlocks, so
// that only an IP or CIDR entry opens them, never a host name. These three
// only, each named in its vendor's documentation: other metadata services may
// lie in the private ranges as well and stay open to a host name.
var metadataBlocks = mustPrefixes(
	"100.100.100.200/32", // Alibaba Cloud ECS metadata service
	"fd00:ec2::/32",      // AWS Nitro: IMDS (::254), DNS (::253), NTP (::123)
	"fd20:ce::254/128",   // Google Compute Engine metadata server (IPv6-only VMs)
)

func inPrefixes(list []netip.Prefix, ip netip.Addr) bool {
	for _, b := range list {
		if b.Contains(ip) {
			return true
		}
	}
	return false
}

// cloudHostBlocks are public addresses that a cloud provider answers inside
// its own network for the virtual machine itself: Azure's virtual host
// address (WireServer, which gives the VM agent its goal state, extension
// settings and certificates; also DNS and health probes). They are refused
// like special-purpose blocks; only an IP or CIDR entry of the operator's
// allowlist opens them, never a host name.
var cloudHostBlocks = mustPrefixes(
	"168.63.129.16/32", // Azure host address
)

var globalUnicast6 = netip.MustParsePrefix("2000::/3")

// specialBlocks are the IANA IPv4 and IPv6 special-purpose address blocks
// (RFC 6890 and its registries), plus multicast and the reserved IPv4 block.
// Several IPv6 blocks lie outside 2000::/3 and are refused by that rule as
// well; they are listed for clarity.
var specialBlocks = append(mustPrefixes(
	"0.0.0.0/8",       // this network
	"10.0.0.0/8",      // private
	"100.64.0.0/10",   // shared address space
	"127.0.0.0/8",     // loopback
	"169.254.0.0/16",  // link-local, cloud metadata services
	"172.16.0.0/12",   // private
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // documentation
	"192.31.196.0/24", // AS112
	"192.52.193.0/24", // AMT
	"192.88.99.0/24",  // 6to4 relay anycast
	"192.168.0.0/16",  // private
	"192.175.48.0/24", // AS112 direct delegation
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // documentation
	"203.0.113.0/24",  // documentation
	"224.0.0.0/4",     // multicast
	"240.0.0.0/4",     // reserved, includes the limited broadcast address
), mustPrefixes(
	"::/128",            // unspecified
	"::1/128",           // loopback
	"::/96",             // IPv4-compatible
	"64:ff9b::/96",      // NAT64
	"64:ff9b:1::/48",    // local-use NAT64
	"100::/64",          // discard-only
	"2001::/23",         // IETF protocol assignments, includes Teredo 2001::/32
	"2001:db8::/32",     // documentation
	"2002::/16",         // 6to4
	"2620:4f:8000::/48", // AS112
	"3fff::/20",         // documentation
	"5f00::/16",         // segment routing SIDs
	"fc00::/7",          // unique local
	"fe80::/10",         // link-local
	"ff00::/8",          // multicast
)...)

func mustPrefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}
