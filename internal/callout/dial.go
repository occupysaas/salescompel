package callout

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"syscall"
	"time"
)

// Resolver looks up the addresses of a host name. *net.Resolver satisfies it.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// dialInfo travels from Exchange to the dial in the request's context. The
// transport detaches its dial from the request's cancellation but keeps its
// values, so the deadline travels here as well.
type dialInfo struct {
	plainHTTP bool
	deadline  time.Time
}

type dialKey struct{}

var errNoAddress = errors.New("callout: host has no address")

// dialContext is the transport's only way to open a connection. The host
// name allowlist is decided here, before resolution, from the host of the
// dial address; every address is then checked again in the dialer's Control
// function, on the address actually being dialed.
func (c *Client) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	info, ok := ctx.Value(dialKey{}).(dialInfo)
	if !ok {
		// Only Exchange dials; anything else is refused.
		return nil, refusal(reasonScheme)
	}
	if !info.deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, info.deadline)
		defer cancel()
	}
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, refusal(reasonSpecial)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, refusal(reasonPort)
	}
	hostAllowed := c.Policy.HostAllowed(host)

	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else {
		addrs, err = c.resolver().LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
	}
	if len(addrs) == 0 {
		return nil, errNoAddress
	}

	var refused *Error
	var lastErr error
	for _, ip := range addrs {
		conn, err := c.dialOne(ctx, network, ip.Unmap(), port, hostAllowed, info.plainHTTP)
		if err == nil {
			if !info.deadline.IsZero() {
				if err := conn.SetDeadline(info.deadline); err != nil {
					conn.Close()
					return nil, err
				}
			}
			return conn, nil
		}
		var ce *Error
		if errors.As(err, &ce) && ce.Kind == KindAddress {
			refused = ce
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	if refused != nil {
		return nil, refused
	}
	return nil, lastErr
}

// dialOne dials one address with a copy of the client's dialer whose
// Control function checks the address the socket is about to connect to.
// The dialer's own Control functions run after the check.
func (c *Client) dialOne(ctx context.Context, network string, ip netip.Addr, port int, hostAllowed, plainHTTP bool) (net.Conn, error) {
	d := net.Dialer{}
	if c.Dialer != nil {
		d = *c.Dialer
	}
	policy := c.Policy
	nextCtx, next := d.ControlContext, d.Control
	d.Control = nil
	d.ControlContext = func(ctx context.Context, network, address string, rc syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return refusal(reasonSpecial)
		}
		if err := policy.CheckAddr(ap.Addr(), int(ap.Port()), hostAllowed, plainHTTP); err != nil {
			return err
		}
		if nextCtx != nil {
			return nextCtx(ctx, network, address, rc)
		}
		if next != nil {
			return next(network, address, rc)
		}
		return nil
	}
	return d.DialContext(ctx, network, netip.AddrPortFrom(ip, uint16(port)).String())
}

func (c *Client) resolver() Resolver {
	if c.Resolver != nil {
		return c.Resolver
	}
	return net.DefaultResolver
}
