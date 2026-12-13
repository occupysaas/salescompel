package platform

import (
	"net/http"
	"net/netip"
	"strings"
)

// clientAddr names the client a request comes from, as the key of the
// address throttle. It is the connection's remote address, unless that is a
// trusted proxy: then it is the rightmost X-Forwarded-For entry that is not
// itself trusted. Entries further left are whatever the client sent.
//
// ignored reports an X-Forwarded-For header from a peer that is not trusted.
// The header is not believed; it may show a proxy nobody named.
func clientAddr(r *http.Request, trusted []netip.Prefix) (key string, ignored bool) {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		// No address to tell clients apart by: they share one bucket.
		return r.RemoteAddr, false
	}
	addr := plainAddr(remote.Addr())
	lines := r.Header.Values("X-Forwarded-For")
	if !trustedAddr(addr, trusted) {
		return addrKey(addr), len(lines) > 0
	}
	if forwarded, ok := forwardedAddr(lines, trusted); ok {
		addr = forwarded
	}
	return addrKey(addr), false
}

// forwardedAddr walks the header from the right. An entry that is not an
// address ends the walk without a result: what stands left of it can't be
// trusted either. Some gateways add the client's port, as 198.51.100.1:5678
// or [2001:db8::1]:443; the port is dropped.
func forwardedAddr(lines []string, trusted []netip.Prefix) (netip.Addr, bool) {
	rest := strings.Join(lines, ",")
	for rest != "" {
		i := strings.LastIndexByte(rest, ',')
		addr, err := forwardedEntry(strings.TrimSpace(rest[i+1:]))
		if err != nil {
			return netip.Addr{}, false
		}
		if addr = plainAddr(addr); !trustedAddr(addr, trusted) {
			return addr, true
		}
		rest = rest[:max(i, 0)]
	}
	return netip.Addr{}, false
}

func forwardedEntry(entry string) (netip.Addr, error) {
	if addr, err := netip.ParseAddr(entry); err == nil {
		return addr, nil
	}
	withPort, err := netip.ParseAddrPort(entry)
	return withPort.Addr(), err
}

// plainAddr drops what would give one host several names: the IPv4-mapped
// IPv6 form and the zone.
func plainAddr(a netip.Addr) netip.Addr { return a.Unmap().WithZone("") }

func trustedAddr(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// addrKey is the address itself for IPv4 and its /64 for IPv6, because one
// IPv6 subscriber holds at least a /64.
func addrKey(a netip.Addr) string {
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return a.String()
	}
	return p.String()
}
