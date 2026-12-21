package datasource

import (
	"net"
	"strings"
	"testing"
)

func TestValidateConnectionPortRules(t *testing.T) {
	policy := NetworkPolicy{AllowedPorts: []int{5432}, AllowPrivateRanges: true}
	if _, err := policy.ValidateConnection("demo-db", 9999); err == nil {
		t.Fatal("disallowed port must be rejected before DNS")
	}
	if _, err := policy.ValidateConnection("", 5432); err == nil {
		t.Fatal("empty host must be rejected")
	}
}

func TestValidateConnectionLinkLocalAlwaysDenied(t *testing.T) {
	// Cloud metadata endpoint: denied even when private ranges are allowed and
	// the host is on the allowlist.
	policy := NetworkPolicy{
		AllowPrivateRanges: true,
		AllowLoopback:      true,
		AllowedHosts:       []string{"169.254.169.254"},
		AllowedPorts:       []int{5432, 80},
	}
	for _, port := range []int{5432, 80} {
		if _, err := policy.ValidateConnection("169.254.169.254", port); err == nil {
			t.Fatalf("link-local metadata endpoint must always be denied (port %d)", port)
		}
	}
}

func TestValidateConnectionClassifiesLiteralIPs(t *testing.T) {
	open := NetworkPolicy{AllowPrivateRanges: true, AllowLoopback: true}
	strict := NetworkPolicy{}

	allowed := []struct {
		host string
		pol  NetworkPolicy
	}{
		{"10.0.0.5", open},
		{"172.16.0.9", open},
		{"192.168.1.10", open},
		{"fd00::5", open},
		{"127.0.0.1", open},
		{"8.8.8.8", strict},
	}
	for _, tc := range allowed {
		if _, err := tc.pol.ValidateConnection(tc.host, 5432); err != nil {
			t.Errorf("%s: unexpected rejection: %v", tc.host, err)
		}
	}

	denied := []struct {
		host string
		pol  NetworkPolicy
	}{
		{"10.0.0.5", strict},
		{"192.168.1.10", strict},
		{"127.0.0.1", strict},
		{"169.254.169.254", open},
		{"224.0.0.1", open}, // multicast
		{"0.0.0.0", open},   // unspecified
		{"::1", strict},     // v6 loopback under strict
		{"fd00::1", strict}, // v6 unique-local under strict
	}
	for _, tc := range denied {
		if _, err := tc.pol.ValidateConnection(tc.host, 5432); err == nil {
			t.Errorf("%s: must be rejected", tc.host)
		}
	}
}

func TestValidateConnectionHostname(t *testing.T) {
	// localhost resolves to loopback; denied unless loopback allowed.
	allowLoop := NetworkPolicy{AllowLoopback: true}
	if _, err := allowLoop.ValidateConnection("localhost", 5432); err != nil {
		t.Fatalf("localhost with loopback allowed must pass: %v", err)
	}
	strict := NetworkPolicy{}
	if _, err := strict.ValidateConnection("localhost", 5432); err == nil {
		t.Fatal("localhost under strict policy must be denied")
	}
}

func TestParsePorts(t *testing.T) {
	if got := ParsePorts(""); got != nil {
		t.Fatalf("empty input must yield nil, got %v", got)
	}
	if got := ParsePorts("5432, 5433,x,70000"); len(got) != 2 || got[0] != 5432 || got[1] != 5433 {
		t.Fatalf("ParsePorts: %v", got)
	}
}

func TestHostAllowedCaseAndDot(t *testing.T) {
	policy := NetworkPolicy{AllowedHosts: []string{"DB.Example.com."}}
	if !policy.hostAllowed("db.example.com") {
		t.Fatal("allowlist must be case-insensitive and ignore trailing dots")
	}
	if policy.hostAllowed("other.example.com") {
		t.Fatal("non-listed host must not pass")
	}
}

// TestValidateConnectionReturnsPinnedAddresses pins the contract the driver
// relies on: every host form yields the validated addresses to dial, so
// hostnames are pinned exactly like IP literals.
func TestValidateConnectionReturnsPinnedAddresses(t *testing.T) {
	open := NetworkPolicy{AllowPrivateRanges: true, AllowLoopback: true}

	ips, err := open.ValidateConnection("localhost", 5432)
	if err != nil {
		t.Fatalf("localhost must pass: %v", err)
	}
	if len(ips) == 0 {
		t.Fatal("a hostname must return the addresses it resolved to")
	}
	for _, ip := range ips {
		if !ip.IsLoopback() {
			t.Fatalf("localhost resolved to a non-loopback address %q", ip)
		}
	}

	for _, host := range []string{"10.0.0.5", "[fd00::5]"} {
		ips, err := open.ValidateConnection(host, 5432)
		if err != nil {
			t.Fatalf("%s must pass: %v", host, err)
		}
		if len(ips) != 1 || !ips[0].Equal(net.ParseIP(strings.Trim(host, "[]"))) {
			t.Fatalf("%s must pin exactly its own address, got %v", host, ips)
		}
	}

	// The gate runs before any DNS lookup, so an unresolvable host on a
	// closed port reports the port, not a resolution failure.
	if _, err := open.ValidateConnection("does-not-exist.invalid", 9999); err == nil ||
		!strings.Contains(err.Error(), "port 9999") {
		t.Fatalf("port rule must fire before DNS, got %v", err)
	}
}

// TestAllowedHostsGatesAndExemptions defines what the host allowlist does:
// it gates which hosts may be used, and exempts a listed host from the
// private-range rule only — never from link-local, loopback or ports.
func TestAllowedHostsGatesAndExemptions(t *testing.T) {
	gated := NetworkPolicy{AllowedHosts: []string{"DB.Internal."}}

	if _, err := gated.ValidateConnection("other.internal", 5432); err == nil ||
		!strings.Contains(err.Error(), "allowlist") {
		t.Fatalf("a host outside a non-empty allowlist must be denied, got %v", err)
	}
	if _, err := gated.ValidateConnection("10.0.0.5", 5432); err == nil {
		t.Fatal("an unlisted IP literal must be denied by the gate")
	}

	// Listed private host: allowed although private ranges are off.
	strictListed := NetworkPolicy{AllowedHosts: []string{"10.0.0.5"}}
	ips, err := strictListed.ValidateConnection("10.0.0.5", 5432)
	if err != nil {
		t.Fatalf("a listed host is exempt from the private-range rule: %v", err)
	}
	if len(ips) != 1 || ips[0].String() != "10.0.0.5" {
		t.Fatalf("a listed host must still return its validated addresses, got %v", ips)
	}

	notExempt := []struct {
		name   string
		policy NetworkPolicy
		host   string
		port   int
	}{
		{"listed link-local is still denied", NetworkPolicy{AllowedHosts: []string{"169.254.169.254"}, AllowedPorts: []int{80}}, "169.254.169.254", 80},
		{"listed loopback is still denied", NetworkPolicy{AllowedHosts: []string{"127.0.0.1"}}, "127.0.0.1", 5432},
		{"listed host on a closed port is denied", NetworkPolicy{AllowedHosts: []string{"db.internal"}, AllowedPorts: []int{5432}}, "db.internal", 6379},
	}
	for _, tc := range notExempt {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.policy.ValidateConnection(tc.host, tc.port); err == nil {
				t.Fatalf("%s must be denied", tc.host)
			}
		})
	}

	// An empty allowlist imposes no gate (the default).
	if _, err := (NetworkPolicy{AllowPrivateRanges: true}).ValidateConnection("10.0.0.5", 5432); err != nil {
		t.Fatalf("empty allowlist must not gate: %v", err)
	}
}
