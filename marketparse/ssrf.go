package marketparse

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxRedirects = 10

var errBlockedAddress = errors.New("address is not publicly routable")

// blockedIPv4 lists special-purpose IPv4 ranges that must never be reached from
// user-supplied URLs (in addition to the checks done by net.IP methods).
var blockedIPv4 = mustCIDRs(
	"0.0.0.0/8",          // current network / unspecified
	"10.0.0.0/8",         // RFC1918
	"100.64.0.0/10",      // CGNAT / Tailscale
	"127.0.0.0/8",        // loopback
	"169.254.0.0/16",     // link-local / cloud metadata
	"172.16.0.0/12",      // RFC1918
	"192.0.0.0/24",       // IETF protocol assignments
	"192.0.2.0/24",       // TEST-NET-1
	"192.88.99.0/24",     // 6to4 relay anycast
	"192.168.0.0/16",     // RFC1918
	"198.18.0.0/15",      // benchmarking
	"198.51.100.0/24",    // TEST-NET-2
	"203.0.113.0/24",     // TEST-NET-3
	"224.0.0.0/4",        // multicast
	"240.0.0.0/4",        // reserved / broadcast
	"255.255.255.255/32", // broadcast
)

// blockedIPv6 lists special-purpose IPv6 ranges. IPv4-mapped addresses are
// normalised with To4() before this check, so ::ffff:100.64.0.1 is blocked via
// the IPv4 rules.
var blockedIPv6 = mustCIDRs(
	"::/128",         // unspecified
	"::1/128",        // loopback
	"64:ff9b::/96",   // NAT64 (can embed private IPv4)
	"64:ff9b:1::/48", // local-use NAT64
	"100::/64",       // discard-only
	"2001:db8::/32",  // documentation
	"2002::/16",      // 6to4 (can embed private IPv4)
	"fc00::/7",       // unique local
	"fe80::/10",      // link-local
	"ff00::/8",       // multicast
)

func mustCIDRs(cidrs ...string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic(err)
		}
		out = append(out, n)
	}
	return out
}

// isPrivateIP reports whether ip is not a public internet address: loopback,
// RFC1918, CGNAT/Tailscale (100.64.0.0/10), link-local, unspecified, multicast,
// ULA and other non-global ranges are all rejected. IPv4-mapped IPv6 addresses
// are checked against the IPv4 rules.
func isPrivateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
		for _, n := range blockedIPv4 {
			if n.Contains(ip) {
				return true
			}
		}
		return false
	}
	for _, n := range blockedIPv6 {
		if n.Contains(ip) {
			return true
		}
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	// Anything that is not a normal global unicast address is not allowed either.
	return !ip.IsGlobalUnicast()
}

// isPrivateHost reports whether host is a local name, an IP literal in a
// non-public range, or a hostname that resolves to any non-public address.
func isPrivateHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" {
		return true
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return isPrivateIP(ip)
	}
	ips, err := net.DefaultResolver.LookupIP(context.Background(), "ip", host)
	if err != nil {
		// DNS errors are surfaced by the subsequent dial; there is no resolved
		// address to validate here.
		return false
	}
	if len(ips) == 0 {
		return true
	}
	for _, ip := range ips {
		if isPrivateIP(ip) {
			return true
		}
	}
	return false
}

// validateOutboundURL checks scheme and host before a request is made. The
// transport-level dial check repeats this on the resolved IP, so DNS rebinding
// cannot bypass it.
func validateOutboundURL(u *url.URL) error {
	if u == nil {
		return errors.New("nil url")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("empty host")
	}
	if isPrivateHost(host) {
		return errors.New("private address is not allowed")
	}
	return nil
}

// safeDialContext resolves the destination once, rejects any non-public
// resolved address and dials the validated IP directly. This closes the
// TOCTOU/DNS-rebinding gap between a separate lookup and the actual dial.
func safeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if host == "" || port == "" {
			return nil, errors.New("invalid dial address")
		}
		var ips []net.IP
		if ip := net.ParseIP(host); ip != nil {
			ips = []net.IP{ip}
		} else {
			if strings.EqualFold(host, "localhost") {
				return nil, errBlockedAddress
			}
			ips, err = net.DefaultResolver.LookupIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("no addresses for %s", host)
		}
		for _, ip := range ips {
			if isPrivateIP(ip) {
				return nil, errBlockedAddress
			}
		}
		var lastErr error
		for _, ip := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = errBlockedAddress
		}
		return nil, lastErr
	}
}

// checkSafeRedirect validates every redirect hop (scheme + host). The
// transport dial check validates the resolved address of each hop as well.
func checkSafeRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	if err := validateOutboundURL(req.URL); err != nil {
		return err
	}
	return nil
}

// newSafeHTTPClient returns a client with SSRF-safe dialing and redirect
// validation. No environment proxy is used: a proxy would bypass the IP
// allow/deny checks performed at dial time.
func newSafeHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           safeDialContext(dialer),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: timeout,
	}
	return &http.Client{
		Timeout:       timeout,
		Transport:     transport,
		CheckRedirect: checkSafeRedirect,
	}
}
