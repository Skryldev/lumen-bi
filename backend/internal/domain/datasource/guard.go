package datasource

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// NetworkPolicy governs which connection targets the analytical query engine
// may reach. The metadata database, Redis and cloud metadata endpoints must
// never be reachable through it (spec V2 §6.3).
//
// Defaults are fail-closed for link-local addresses (cloud metadata
// endpoints); private-range and loopback behavior is configuration-driven
// because self-hosted deployments legitimately place PostgreSQL on internal
// networks or localhost.
type NetworkPolicy struct {
	// AllowPrivateRanges permits RFC1918 and unique-local addresses
	// (10/8, 172.16/12, 192.168/16, fc00::/7).
	AllowPrivateRanges bool
	// AllowLoopback permits 127/8 and ::1.
	AllowLoopback bool
	// AllowedPorts restricts target ports; empty means only 5432.
	AllowedPorts []int
	// AllowedHosts, when non-empty, restricts connections to exactly these
	// hosts (case-insensitive exact match, trailing dot ignored). A listed
	// host is exempt from the private-range restriction — the operator named
	// it explicitly — but never from the link-local denial, the loopback
	// rule or the port allowlist.
	AllowedHosts []string
}

// DefaultNetworkPolicy is the strict baseline: private ranges and loopback
// denied, port 5432 only. The runtime policy is built from configuration
// (ADR-0015), which allows private ranges by default for self-hosted
// deployments on internal networks. Link-local is never allowed.
func DefaultNetworkPolicy() NetworkPolicy {
	return NetworkPolicy{AllowedPorts: []int{5432}}
}

// ParsePorts converts a comma-separated port list ("5432,5433") to ints.
// Empty input yields nil (caller applies its default).
func ParsePorts(raw string) []int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	ports := make([]int, 0, len(parts))
	for _, part := range parts {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			continue
		}
		ports = append(ports, n)
	}
	return ports
}

// portAllowed reports whether the port passes the configured restriction.
func (p NetworkPolicy) portAllowed(port int) bool {
	if len(p.AllowedPorts) == 0 {
		return port == 5432
	}
	for _, allowed := range p.AllowedPorts {
		if allowed == port {
			return true
		}
	}
	return false
}

func (p NetworkPolicy) hostAllowed(host string) bool {
	for _, allowed := range p.AllowedHosts {
		if strings.EqualFold(strings.TrimSuffix(allowed, "."), strings.TrimSuffix(host, ".")) {
			return true
		}
	}
	return false
}

// ValidateConnection resolves the host, classifies every resolved address
// against the policy and validates the port. It returns the validated
// addresses, which the caller must use for the connection: pinning them
// closes the DNS-rebinding window between validation and dial. Every
// resolved address must pass — a hostname that resolves into both an
// allowed and a denied range is rejected.
func (p NetworkPolicy) ValidateConnection(host string, port int) ([]net.IP, error) {
	if host == "" {
		return nil, fmt.Errorf("connection host is empty")
	}
	if !p.portAllowed(port) {
		return nil, fmt.Errorf("port %d is not permitted for analytical data sources", port)
	}
	listed := p.hostAllowed(host)
	if len(p.AllowedHosts) > 0 && !listed {
		return nil, fmt.Errorf("host %q is not in the data-source host allowlist", host)
	}
	if isLiteralIP(host) {
		trimmed := strings.Trim(host, "[]")
		ip := net.ParseIP(trimmed)
		if ip == nil {
			return nil, fmt.Errorf("invalid IP literal %q", host)
		}
		if err := p.classifyIP(host, ip, listed); err != nil {
			return nil, err
		}
		return []net.IP{ip}, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil, fmt.Errorf("cannot resolve host %q: %w", host, err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("host %q did not resolve to any address", host)
	}
	for _, ip := range ips {
		if err := p.classifyIP(host, ip, listed); err != nil {
			return nil, err
		}
	}
	return ips, nil
}

// classifyIP applies the address rules. Link-local is never allowed; an
// allowlisted host skips only the private-range rule.
func (p NetworkPolicy) classifyIP(host string, ip net.IP, allowlisted bool) error {
	if ip.IsLoopback() && !p.AllowLoopback {
		return fmt.Errorf("loopback address %q is not permitted for host %q", ip, host)
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		// Link-local includes cloud metadata endpoints (169.254.169.254);
		// never permitted, not even for an allowlisted host, because this
		// range is the canonical SSRF target.
		return fmt.Errorf("link-local address %q is not permitted for host %q", ip, host)
	}
	if !allowlisted && (isPrivateIPv4(ip) || isPrivateIPv6(ip)) && !p.AllowPrivateRanges {
		return fmt.Errorf("private address %q is not permitted for host %q (enable private ranges for internal databases)", ip, host)
	}
	if ip.IsMulticast() || ip.IsUnspecified() {
		return fmt.Errorf("address %q is not a valid unicast target", ip)
	}
	return nil
}

func isLiteralIP(host string) bool {
	return net.ParseIP(host) != nil || (strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]"))
}

func isPrivateIPv4(ip net.IP) bool {
	if ip.To4() == nil {
		return false
	}
	return ip.IsPrivate()
}

// unique-local fc00::/7 is not covered by net.IP.IsPrivate for IPv6 in all
// toolchains; classify explicitly by first byte prefix fc/fd.
func isPrivateIPv6(ip net.IP) bool {
	if ip.To4() != nil {
		return false
	}
	b := ip.To16()
	if b == nil {
		return false
	}
	return b[0] == 0xfc || b[0] == 0xfd
}
