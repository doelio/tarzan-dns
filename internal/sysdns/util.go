package sysdns

import "net"

// usable filters a server list down to distinct, non-loopback IP addresses.
func usable(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		ip := net.ParseIP(s)
		if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
