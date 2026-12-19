package netpriv

// vet_test.go: table cover for the address guard (vet.go). Moved here from
// internal/harness/answers_units_test.go with the guard (docs/media-api.md RR12); the cases
// are unchanged, so the blocked classes and the inet_aton loose forms are the same as before.

import (
	"net"
	"strings"
	"testing"
)

func TestParseLooseIP(t *testing.T) {
	cases := []struct {
		host string
		want string // "" = not an IP (goes to DNS)
	}{
		// dotted quads and IPv6 pass through net.ParseIP
		{"127.0.0.1", "127.0.0.1"},
		{"8.8.8.8", "8.8.8.8"},
		{"::1", "::1"},
		// inet_aton forms of 127.0.0.1
		{"2130706433", "127.0.0.1"},
		{"0x7f000001", "127.0.0.1"},
		{"0X7F000001", "127.0.0.1"},
		{"017700000001", "127.0.0.1"},
		{"0177.0.0.1", "127.0.0.1"},
		{"127.1", "127.0.0.1"},
		{"127.0.1", "127.0.0.1"},
		// other numeric forms
		{"0", "0.0.0.0"},
		{"3232235777", "192.168.1.1"},
		// NOT numeric hosts: these must fall through to DNS, not be mis-parsed
		{"example.com", ""},
		{"127.0.0.1.example.com", ""},
		{"localhost", ""},
		{"", ""},
		// out-of-range / malformed
		{"999.1.1.1", ""},
		{"1.2.3.4.5", ""},
		{"4294967296", ""},
		{"0x1.0x2.0x3.0x4.0x5", ""},
		{"1..2", ""},
		{"08", ""}, // invalid octal digit
	}
	for _, c := range cases {
		got := ParseLooseIP(c.host)
		if c.want == "" {
			if got != nil {
				t.Errorf("ParseLooseIP(%q) = %v, want nil (should go to DNS)", c.host, got)
			}
			continue
		}
		if got == nil || !got.Equal(net.ParseIP(c.want)) {
			t.Errorf("ParseLooseIP(%q) = %v, want %s", c.host, got, c.want)
		}
	}
}

func TestVetIPTable(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.8.8.8", "10.0.0.5", "172.16.0.1", "172.31.255.254",
		"192.168.1.1", "169.254.169.254", "0.0.0.0", "224.0.0.1",
		"::1", "fc00::1", "fd12:3456::1", "fe80::1", "::", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.5",
		// Ranges Go's IsPrivate/IsLoopback do NOT cover, and IPv6 forms that embed an
		// IPv4 address (each of these was reachable before the allow-list rewrite).
		"100.64.0.1", "100.100.100.100", "100.127.255.255",
		"192.0.0.1", "198.18.0.1", "198.19.255.255", "240.0.0.1", "255.255.255.255",
		"192.0.2.1", "198.51.100.1", "203.0.113.1",
		"64:ff9b::a9fe:a9fe", "64:ff9b:1::a9fe:a9fe", "2002:a9fe:a9fe::1",
		"::7f00:1", "::ffff:0:7f00:1", "2001::1", "2001:db8::1", "fec0::1",
	}
	for _, s := range blocked {
		if err := VetIP(net.ParseIP(s)); err == nil {
			t.Errorf("VetIP(%s) = nil, want blocked", s)
		} else if !strings.Contains(err.Error(), "blocked address") {
			t.Errorf("VetIP(%s) error %q should name the blocked-address policy", s, err)
		}
	}
	for _, s := range []string{"8.8.8.8", "93.184.216.34", "1.1.1.1", "2606:4700::1111"} {
		if err := VetIP(net.ParseIP(s)); err != nil {
			t.Errorf("VetIP(%s) = %v, want allowed", s, err)
		}
	}
	if err := VetIP(nil); err == nil {
		t.Error("VetIP(nil) should be blocked")
	}
}
