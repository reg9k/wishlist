package marketparse

import (
	"net"
	"testing"
)

func TestIsPrivateIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.5.5",
		"192.168.100.7",
		"169.254.169.254",
		"100.64.0.1",
		"100.99.99.99", // Tailscale range
		"100.127.255.254",
		"0.0.0.0",
		"224.0.0.1",
		"255.255.255.255",
		"::1",
		"::",
		"fc00::1",
		"fd12:3456::1",
		"fe80::1",
		"ff02::1",
		"::ffff:127.0.0.1",
		"::ffff:100.64.0.1",
		"::ffff:169.254.169.254",
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("bad test ip %q", s)
		}
		if !isPrivateIP(ip) {
			t.Errorf("isPrivateIP(%s) = false, want true", s)
		}
	}

	allowed := []string{
		"8.8.8.8",
		"1.1.1.1",
		"93.184.216.34",
		"100.63.255.255",
		"100.128.0.0",
		"2606:4700:4700::1111",
	}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("bad test ip %q", s)
		}
		if isPrivateIP(ip) {
			t.Errorf("isPrivateIP(%s) = true, want false", s)
		}
	}
}

func TestIsPrivateHostLiterals(t *testing.T) {
	private := []string{
		"localhost",
		"foo.localhost",
		"service.local",
		"db.internal",
		"127.0.0.1",
		"100.99.99.99",
		"169.254.169.254",
		"[::1]",
		"",
	}
	for _, h := range private {
		h = trimBrackets(h)
		if !isPrivateHost(h) {
			t.Errorf("isPrivateHost(%q) = false, want true", h)
		}
	}
	for _, h := range []string{"8.8.8.8", "wildberries.ru", "example.com"} {
		if isPrivateHost(h) {
			// example.com must resolve publicly; if DNS is unavailable the
			// function fails open and returns false, so this only fails when
			// the result is genuinely private.
			t.Errorf("isPrivateHost(%q) = true, want false", h)
		}
	}
}

func trimBrackets(h string) string {
	if len(h) >= 2 && h[0] == '[' && h[len(h)-1] == ']' {
		return h[1 : len(h)-1]
	}
	return h
}
