package sysdns

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Changing an adapter's DNS servers on Windows needs administrator rights.
// The executable's manifest asks for them once, at launch, so the changes
// below run directly: netsh for speed, with the DnsClient PowerShell cmdlets
// as the fallback. A copy started without those rights (a development build)
// falls back to one elevated PowerShell per change, which prompts each time.
// Reading the settings uses the Windows API and the registry, no subprocess.

func encode(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		b[i*2], b[i*2+1] = byte(c), byte(c>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func hidden(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

func elevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func psDirect(script string) error {
	inner := "$ErrorActionPreference='Stop'; try { " + script + " } catch { exit 1 }"
	return hidden("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encode(inner)).Run()
}

func psElevated(script string) error {
	// The inner script exits non-zero on failure; -Wait -PassThru surfaces it.
	outer := fmt.Sprintf(
		`$p = Start-Process powershell.exe -Verb RunAs -Wait -PassThru -WindowStyle Hidden -ArgumentList '-NoProfile','-NonInteractive','-EncodedCommand','%s'; exit $p.ExitCode`,
		encode("$ErrorActionPreference='Stop'; try { "+script+" } catch { exit 1 }"))
	return hidden("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encode(outer)).Run()
}

// change runs the netsh commands, or failing that the equivalent PowerShell.
func change(netsh [][]string, script string) error {
	if !elevated() {
		if psElevated(script) != nil {
			return errors.New("E_DENIED")
		}
		return nil
	}
	ok := true
	for _, args := range netsh {
		if hidden("netsh.exe", args...).Run() != nil {
			ok = false
			break
		}
	}
	if !ok && psDirect(script) != nil {
		return errors.New("E_DENIED")
	}
	hidden("ipconfig.exe", "/flushdns").Run()
	return nil
}

type adapter struct {
	Index int
	V4    string // static servers, comma-separated; empty = automatic
	V6    string
	Cur   string // servers currently in effect
	DHCP  string // servers the network offers, whatever is set
	// For telling which network this is.
	Wifi    bool
	Metric  uint32
	Gateway []byte // IPv4 address of the router, if it has one
}

func nameServer(family, guid string) string { return interfaceValue(family, guid, "NameServer") }

func interfaceValue(family, guid, value string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SYSTEM\CurrentControlSet\Services\`+family+`\Parameters\Interfaces\`+guid, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(value)
	return v
}

// adapters lists the connected Ethernet and Wi-Fi adapters that have a
// gateway, with their static DNS settings. Those are read from the registry
// so "automatic" can be told apart from "static".
func adapters() ([]adapter, error) {
	size := uint32(16 << 10)
	var buf []byte
	for {
		buf = make([]byte, size)
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_INCLUDE_GATEWAYS, 0,
			(*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if err == nil {
			break
		}
		if err != windows.ERROR_BUFFER_OVERFLOW {
			return nil, fmt.Errorf("could not read network adapters: %w", err)
		}
	}
	var list []adapter
	for aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); aa != nil; aa = aa.Next {
		if aa.OperStatus != windows.IfOperStatusUp || aa.FirstGatewayAddress == nil {
			continue
		}
		if aa.IfType != windows.IF_TYPE_ETHERNET_CSMACD && aa.IfType != windows.IF_TYPE_IEEE80211 {
			continue
		}
		index := aa.IfIndex
		if index == 0 {
			index = aa.Ipv6IfIndex
		}
		var cur []string
		for d := aa.FirstDnsServerAddress; d != nil; d = d.Next {
			if ip := d.Address.IP(); ip != nil {
				cur = append(cur, ip.String())
			}
		}
		guid := windows.BytePtrToString(aa.AdapterName)
		var gateway []byte
		for g := aa.FirstGatewayAddress; g != nil && gateway == nil; g = g.Next {
			if ip := g.Address.IP(); ip != nil && ip.To4() != nil {
				gateway = ip.To4()
			}
		}
		list = append(list, adapter{
			Index:   int(index),
			V4:      nameServer("Tcpip", guid),
			V6:      nameServer("Tcpip6", guid),
			Cur:     strings.Join(cur, ","),
			DHCP:    interfaceValue("Tcpip", guid, "DhcpNameServer"),
			Wifi:    aa.IfType == windows.IF_TYPE_IEEE80211,
			Metric:  aa.Ipv4Metric,
			Gateway: gateway,
		})
	}
	if len(list) == 0 {
		return nil, errors.New("no connected network adapter was found")
	}
	return list, nil
}

func split(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		out = append(out, p)
	}
	return out
}

func snapshot() (Backup, error) {
	list, err := adapters()
	if err != nil {
		return Backup{}, err
	}
	b := Backup{OS: "windows"}
	for _, a := range list {
		b.Entries = append(b.Entries, Entry{
			Name:    fmt.Sprint(a.Index),
			Servers: append(split(a.V4), split(a.V6)...),
			Extra:   split(a.Cur),
		})
	}
	return b, nil
}

func quoteList(servers []string) string {
	q := make([]string, len(servers))
	for i, s := range servers {
		q[i] = "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return strings.Join(q, ",")
}

func family(server string) string {
	if ip := net.ParseIP(server); ip != nil && ip.To4() == nil {
		return "ipv6"
	}
	return "ipv4"
}

func apply(b Backup, ip string, port int) error {
	if port != 53 {
		return fmt.Errorf("Windows needs the forwarder on port 53, got %d", port)
	}
	var netsh [][]string
	var lines []string
	for _, e := range b.Entries {
		// Both families are set, so a router-provided IPv6 resolver cannot
		// bypass the forwarder (which also listens on ::1).
		for _, s := range []string{ip, "::1"} {
			netsh = append(netsh, []string{"interface", family(s), "set", "dnsservers",
				"name=" + e.Name, "source=static", "address=" + s, "register=primary", "validate=no"})
		}
		lines = append(lines,
			fmt.Sprintf("Set-DnsClientServerAddress -InterfaceIndex %s -ServerAddresses %s", e.Name, quoteList([]string{ip, "::1"})),
		)
	}
	lines = append(lines, "Clear-DnsClientCache")
	return change(netsh, strings.Join(lines, "; "))
}

func restore(b Backup) error {
	var netsh [][]string
	var lines []string
	for _, e := range b.Entries {
		for _, f := range []string{"ipv4", "ipv6"} {
			netsh = append(netsh, []string{"interface", f, "set", "dnsservers", "name=" + e.Name, "source=dhcp"})
		}
		seen := map[string]int{}
		for _, s := range e.Servers {
			f := family(s)
			seen[f]++
			if seen[f] == 1 {
				netsh = append(netsh, []string{"interface", f, "set", "dnsservers",
					"name=" + e.Name, "source=static", "address=" + s, "register=primary", "validate=no"})
			} else {
				netsh = append(netsh, []string{"interface", f, "add", "dnsservers",
					"name=" + e.Name, "address=" + s, fmt.Sprintf("index=%d", seen[f]), "validate=no"})
			}
		}
		lines = append(lines, fmt.Sprintf("Set-DnsClientServerAddress -InterfaceIndex %s -ResetServerAddresses", e.Name))
		if len(e.Servers) > 0 {
			lines = append(lines, fmt.Sprintf("Set-DnsClientServerAddress -InterfaceIndex %s -ServerAddresses %s", e.Name, quoteList(e.Servers)))
		}
	}
	lines = append(lines, "Clear-DnsClientCache")
	return change(netsh, strings.Join(lines, "; "))
}

func originalServers() []string {
	var out []string
	if b, ok := loadBackup(); ok {
		for _, e := range b.Entries {
			out = append(out, e.Servers...)
			out = append(out, e.Extra...)
		}
	} else if list, err := adapters(); err == nil {
		for _, a := range list {
			out = append(out, split(a.Cur)...)
		}
	}
	return usable(out)
}

// check reports an adapter whose first resolver is not the forwarder.
func check(ip string) string {
	list, err := adapters()
	if err != nil {
		return ""
	}
	for _, a := range list {
		cur := split(a.Cur)
		if len(cur) > 0 && cur[0] != ip && cur[0] != "::1" {
			return "W_OVERRIDE|" + cur[0]
		}
	}
	return ""
}
