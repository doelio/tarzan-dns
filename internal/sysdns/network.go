package sysdns

import "strings"

// Network is the network the computer reaches the internet through.
type Network struct {
	// Kind is "wifi" or "wired". It is empty when there is no network, or
	// when the default route is a tunnel.
	Kind string `json:"kind"`
	// ID is the hardware address of the network's router: what one network
	// is told from another by. Operating systems give out the Wi-Fi name only
	// to programs allowed to know where the computer is; the router's address
	// needs no permission, and works for a cable too. Empty when not known.
	ID string `json:"id"`
	// Name is the Wi-Fi name, where the system reveals it.
	Name string `json:"name"`
}

const (
	KindWifi  = "wifi"
	KindWired = "wired"
)

// CurrentNetwork says which network the computer is on right now. Name is
// left empty; WifiName fills it in.
func CurrentNetwork() Network { return currentNetwork() }

// WifiName returns the name of the Wi-Fi network in use, or an empty string
// when there is none or the system keeps it to itself.
func WifiName() string { return wifiName() }

// NetworkServers lists the DNS servers the network itself offers: the ones
// the computer would be using without tarzanDNS. It may be empty.
func NetworkServers() []string { return networkServers() }

// hardware puts a hardware address in one form: lower case, two digits per
// byte. It returns an empty string for anything that is not one.
func hardware(s string) string {
	parts := strings.Split(strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "-", ":")), ":")
	if len(parts) != 6 {
		return ""
	}
	zero := true
	for i, p := range parts {
		if len(p) == 1 {
			p = "0" + p
		}
		if len(p) != 2 || strings.Trim(p, "0123456789abcdef") != "" {
			return ""
		}
		if p != "00" {
			zero = false
		}
		parts[i] = p
	}
	if zero {
		return ""
	}
	return strings.Join(parts, ":")
}
