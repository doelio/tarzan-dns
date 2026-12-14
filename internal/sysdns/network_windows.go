package sysdns

import (
	"encoding/binary"
	"fmt"
	"regexp"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procSendARP = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("SendARP")

// routerAddress asks for the hardware address behind an IPv4 address on the
// local network.
func routerAddress(ip []byte) string {
	if len(ip) != 4 {
		return ""
	}
	var mac [8]byte
	size := uint32(6)
	r, _, _ := procSendARP.Call(uintptr(binary.LittleEndian.Uint32(ip)), 0,
		uintptr(unsafe.Pointer(&mac[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 || size != 6 {
		return ""
	}
	return hardware(fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", mac[0], mac[1], mac[2], mac[3], mac[4], mac[5]))
}

// currentNetwork picks, among the connected Ethernet and Wi-Fi adapters with
// a gateway, the one Windows prefers (the lowest metric).
func currentNetwork() Network {
	list, err := adapters()
	if err != nil {
		return Network{}
	}
	best := list[0]
	for _, a := range list[1:] {
		if a.Metric < best.Metric {
			best = a
		}
	}
	n := Network{Kind: KindWired}
	if best.Wifi {
		n.Kind = KindWifi
	}
	n.ID = routerAddress(best.Gateway)
	return n
}

var ssidLine = regexp.MustCompile(`(?m)^\s*SSID\s*:\s*(.+?)\s*$`)

// wifiName reads the name from netsh. Recent versions of Windows give it
// only to programs with access to the computer's location; then it is empty.
func wifiName() string {
	if n := currentNetwork(); n.Kind != KindWifi {
		return ""
	}
	out, err := hidden("netsh.exe", "wlan", "show", "interfaces").Output()
	if err != nil {
		return ""
	}
	if m := ssidLine.FindSubmatch(out); m != nil {
		return string(m[1])
	}
	return ""
}

func networkServers() []string {
	var out []string
	if b, ok := loadBackup(); ok {
		for _, e := range b.Entries {
			out = append(out, e.Servers...) // set by hand before tarzanDNS took over
		}
		if list, err := adapters(); err == nil {
			for _, a := range list {
				out = append(out, split(a.DHCP)...)
			}
		}
		for _, e := range b.Entries {
			out = append(out, e.Extra...)
		}
		return usable(out)
	}
	return originalServers()
}
