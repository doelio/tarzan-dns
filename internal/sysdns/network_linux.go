package sysdns

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// primaryRoute returns the router and interface of the default route with
// the lowest metric.
func primaryRoute() (gateway, dev string) {
	best := -1
	for _, fam := range []string{"-4", "-6"} {
		out, err := exec.Command("ip", "-o", fam, "route", "show", "default").Output()
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Fields(l)
			var via, d string
			metric := 0
			for i := 0; i < len(f)-1; i++ {
				switch f[i] {
				case "via":
					via = f[i+1]
				case "dev":
					d = f[i+1]
				case "metric":
					metric, _ = strconv.Atoi(f[i+1])
				}
			}
			if d != "" && (best < 0 || metric < best) {
				best, gateway, dev = metric, via, d
			}
		}
		if dev != "" {
			return gateway, dev
		}
	}
	return "", ""
}

func currentNetwork() Network {
	gateway, dev := primaryRoute()
	var n Network
	if dev == "" {
		return n
	}
	if _, err := os.Stat("/sys/class/net/" + dev + "/wireless"); err == nil {
		n.Kind = KindWifi
	} else if _, err := os.Stat("/sys/class/net/" + dev + "/device"); err == nil {
		n.Kind = KindWired
	} else {
		return n // a tunnel or other virtual interface
	}
	if gateway != "" {
		out, _ := exec.Command("ip", "neigh", "show", gateway, "dev", dev).Output()
		f := strings.Fields(string(out))
		for i := 0; i < len(f)-1; i++ {
			if f[i] == "lladdr" {
				n.ID = hardware(f[i+1])
			}
		}
	}
	return n
}

func wifiName() string {
	_, dev := primaryRoute()
	if dev == "" {
		return ""
	}
	if _, err := os.Stat("/sys/class/net/" + dev + "/wireless"); err != nil {
		return ""
	}
	if out, err := exec.Command("iwgetid", "-r", dev).Output(); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	// NetworkManager names a Wi-Fi connection after the network by default.
	if out, err := exec.Command("nmcli", "-g", "GENERAL.CONNECTION", "device", "show", dev).Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// networkServers falls back on the servers set for the whole machine (in
// resolved.conf) when the link itself has none.
func networkServers() []string {
	if list := originalServers(); len(list) > 0 {
		return list
	}
	out, err := exec.Command("resolvectl", "dns").Output()
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(out), "\n") {
		if rest, ok := strings.CutPrefix(line, "Global:"); ok {
			return usable(strings.Fields(rest))
		}
	}
	return nil
}
