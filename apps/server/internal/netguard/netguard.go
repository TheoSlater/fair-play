// Package netguard makes HTTP clients for addresses an administrator typed
// in, such as a custom catalogue, that must never reach this machine or its
// private services.
//
// The address is checked where it matters: at connect time, against the IP
// actually dialled, so a name that resolves to a public address when checked
// and a private one when fetched (DNS rebinding) is still refused. Redirects
// are refused outright, responses and timeouts are bounded by the caller.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// Policy says which addresses a client may reach.
type Policy struct {
	// AllowPrivate admits RFC 1918, unique-local and CGNAT addresses: an
	// administrator's explicit choice for a service on their own network.
	// Loopback, link-local (cloud metadata), multicast and unspecified
	// addresses are refused whatever it says.
	AllowPrivate bool
	// Timeout bounds a whole request; zero is 10 seconds.
	Timeout time.Duration
}

// ErrRefused is a connection to an address the policy does not allow.
var ErrRefused = errors.New("address not allowed")

// ErrRedirect is a redirect the client refused.
var ErrRedirect = errors.New("redirect refused")

// Check reports whether the policy allows ip.
func (p Policy) Check(ip netip.Addr) error {
	ip = ip.Unmap()
	switch {
	case !ip.IsValid(), ip.IsUnspecified(), ip.IsLoopback(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(),
		ip.IsInterfaceLocalMulticast(), ip.IsMulticast():
		return fmt.Errorf("%w: %s", ErrRefused, ip)
	case ip.Is4() && ip.As4()[0] == 0, ip == netip.MustParseAddr("255.255.255.255"):
		return fmt.Errorf("%w: %s", ErrRefused, ip)
	case private(ip) && !p.AllowPrivate:
		return fmt.Errorf("%w: %s is private", ErrRefused, ip)
	}
	return nil
}

var (
	cgnat     = netip.MustParsePrefix("100.64.0.0/10")
	benchmark = netip.MustParsePrefix("198.18.0.0/15")
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
)

func private(ip netip.Addr) bool {
	return ip.IsPrivate() || cgnat.Contains(ip) || benchmark.Contains(ip) || nat64.Contains(ip)
}

// dialHook lets tests reach a local fake while keeping every other check.
var dialHook func(address string) bool

// Client is an HTTP client that only connects where the policy allows and
// never follows a redirect. It uses no proxy from the environment.
func (p Policy) Client() *http.Client {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		if dialHook != nil && dialHook(address) {
			return nil
		}
		addrPort, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("%w: %s", ErrRefused, address)
		}
		return p.Check(addrPort.Addr())
	}}
	transport := &http.Transport{
		Proxy:                  nil,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           4,
		IdleConnTimeout:        60 * time.Second,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  timeout,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return &http.Client{Timeout: timeout, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return ErrRedirect }}
}

// Resolve checks every address a host name resolves to now, for an early,
// readable answer in setup. The connect-time check still decides.
func (p Policy) Resolve(ctx context.Context, host string) error {
	if ip, err := netip.ParseAddr(host); err == nil {
		return p.Check(ip)
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return err
	}
	if len(addrs) == 0 {
		return fmt.Errorf("%w: %s has no address", ErrRefused, host)
	}
	for _, ip := range addrs {
		if err := p.Check(ip); err != nil {
			return err
		}
	}
	return nil
}
