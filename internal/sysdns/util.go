package sysdns

import (
	"net/netip"
	"strings"
)

// usable filters a server list down to distinct addresses a lookup can be
// sent to. resolvectl writes a server as "1.1.1.1#name" when it has a name
// for TLS, and a router that announces itself over IPv6 as "fe80::1%eth0":
// the name is dropped, the interface is kept, since the address means
// nothing without it.
func usable(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s, _, _ = strings.Cut(s, "#")
		ip, err := netip.ParseAddr(s)
		if err != nil || ip.IsLoopback() || ip.IsUnspecified() || seen[s] {
			continue
		}
		if ip.IsLinkLocalUnicast() && ip.Zone() == "" {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// notLocal drops servers on this computer itself, with or without a port.
func notLocal(in []string) []string {
	var out []string
	for _, s := range in {
		host, _, _ := strings.Cut(s, "#")
		if ap, err := netip.ParseAddrPort(host); err == nil {
			host = ap.Addr().String()
		}
		if ip, err := netip.ParseAddr(host); err == nil && ip.IsLoopback() {
			continue
		}
		out = append(out, s)
	}
	return out
}
