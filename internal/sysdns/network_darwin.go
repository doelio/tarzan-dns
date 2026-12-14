package sysdns

import (
	"os/exec"
	"regexp"
	"strings"
	"sync"
)

var (
	gatewayLine   = regexp.MustCompile(`(?m)^\s*gateway:\s*(\S+)`)
	interfaceLine = regexp.MustCompile(`(?m)^\s*interface:\s*(\S+)`)
	arpLine       = regexp.MustCompile(`\bat\s+([0-9a-fA-F:]+)\s+on\b`)
	dhcpDNSLine   = regexp.MustCompile(`(?m)^domain_name_server[^{]*\{([^}]*)\}`)
)

// defaultRoute returns the router and the interface of the default route.
func defaultRoute() (gateway, dev string) {
	for _, family := range []string{"-inet", "-inet6"} {
		out, err := exec.Command("/sbin/route", "-n", "get", family, "default").Output()
		if err != nil {
			continue
		}
		g, d := gatewayLine.FindSubmatch(out), interfaceLine.FindSubmatch(out)
		if g != nil && d != nil {
			return string(g[1]), string(d[1])
		}
	}
	return "", ""
}

var (
	wifiOnce sync.Once
	wifiDevs map[string]bool
)

// wifiDevice reports whether dev is a Wi-Fi interface.
func wifiDevice(dev string) bool {
	wifiOnce.Do(func() {
		wifiDevs = map[string]bool{}
		out, _ := exec.Command(networksetup, "-listallhardwareports").Output()
		lines := strings.Split(string(out), "\n")
		for i := 0; i < len(lines)-1; i++ {
			port, ok := strings.CutPrefix(lines[i], "Hardware Port: ")
			if !ok || !(strings.Contains(port, "Wi-Fi") || strings.Contains(port, "AirPort")) {
				continue
			}
			if d, ok := strings.CutPrefix(lines[i+1], "Device: "); ok {
				wifiDevs[strings.TrimSpace(d)] = true
			}
		}
	})
	return wifiDevs[dev]
}

// routerAddress returns the hardware address the system has for gateway.
func routerAddress(gateway, dev string) string {
	if strings.Contains(gateway, ":") {
		out, _ := exec.Command("/usr/sbin/ndp", "-an").Output()
		for _, l := range strings.Split(string(out), "\n") {
			if f := strings.Fields(l); len(f) >= 3 && f[0] == gateway && f[2] == dev {
				return hardware(f[1])
			}
		}
		return ""
	}
	out, _ := exec.Command("/usr/sbin/arp", "-n", gateway).Output()
	if m := arpLine.FindSubmatch(out); m != nil {
		return hardware(string(m[1]))
	}
	return ""
}

func currentNetwork() Network {
	gateway, dev := defaultRoute()
	var n Network
	switch {
	case dev == "":
		return n
	case wifiDevice(dev):
		n.Kind = KindWifi
	case strings.HasPrefix(dev, "en"):
		n.Kind = KindWired
	default:
		return n // a tunnel: the network underneath is not ours to judge
	}
	n.ID = routerAddress(gateway, dev)
	return n
}

var wifiNameLine = regexp.MustCompile(`(?m)^Current (?:Wi-Fi|AirPort) Network:\s*(.+)$`)

// wifiName works on older versions of macOS. Newer ones give the name only
// to programs with access to the computer's location, which tarzanDNS does
// not ask for.
func wifiName() string {
	_, dev := defaultRoute()
	if dev == "" || !wifiDevice(dev) {
		return ""
	}
	out, _ := exec.Command(networksetup, "-getairportnetwork", dev).Output()
	if m := wifiNameLine.FindSubmatch(out); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

func networkServers() []string {
	var out []string
	b, applied := loadBackup()
	for _, e := range b.Entries {
		out = append(out, e.Servers...) // set by hand before tarzanDNS took over
	}
	if _, dev := defaultRoute(); dev != "" {
		packet, _ := exec.Command("/usr/sbin/ipconfig", "getpacket", dev).Output()
		if m := dhcpDNSLine.FindSubmatch(packet); m != nil {
			for _, s := range strings.Split(string(m[1]), ",") {
				out = append(out, strings.TrimSpace(s))
			}
		}
	}
	if !applied {
		for _, s := range effective() {
			if !strings.Contains(s, "%") {
				out = append(out, s)
			}
		}
	}
	return usable(out)
}
