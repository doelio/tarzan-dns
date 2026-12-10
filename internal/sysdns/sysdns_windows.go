package sysdns

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"
)

// Windows support uses PowerShell's DnsClient cmdlets. Reading needs no
// privileges; changing settings runs one elevated PowerShell (a UAC prompt).

func encode(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		b[i*2], b[i*2+1] = byte(c), byte(c>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func ps(script string) ([]byte, error) {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encode(script))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Output()
}

func psElevated(script string) error {
	// The inner script exits non-zero on failure; -Wait -PassThru surfaces it.
	outer := fmt.Sprintf(
		`$p = Start-Process powershell.exe -Verb RunAs -Wait -PassThru -WindowStyle Hidden -ArgumentList '-NoProfile','-NonInteractive','-EncodedCommand','%s'; exit $p.ExitCode`,
		encode("$ErrorActionPreference='Stop'; try { "+script+" } catch { exit 1 }"))
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encode(outer))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		return errors.New("E_DENIED")
	}
	return nil
}

type adapter struct {
	Index int    `json:"Index"`
	V4    string `json:"V4"` // static servers, comma-separated; empty = automatic
	V6    string `json:"V6"`
	Cur   string `json:"Cur"` // servers currently in effect
}

// adapters lists connected physical adapters with their static DNS settings,
// read from the registry so "automatic" can be told apart from "static".
func adapters() ([]adapter, error) {
	script := `
$r = @()
Get-NetAdapter -Physical | Where-Object Status -eq 'Up' | ForEach-Object {
  $g = $_.InterfaceGuid
  $v4 = (Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\$g" -Name NameServer -ErrorAction SilentlyContinue).NameServer
  $v6 = (Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip6\Parameters\Interfaces\$g" -Name NameServer -ErrorAction SilentlyContinue).NameServer
  $cur = (Get-DnsClientServerAddress -InterfaceIndex $_.ifIndex -ErrorAction SilentlyContinue | ForEach-Object { $_.ServerAddresses }) -join ','
  $r += [pscustomobject]@{ Index = $_.ifIndex; V4 = "$v4"; V6 = "$v6"; Cur = "$cur" }
}
ConvertTo-Json -InputObject @($r) -Compress`
	out, err := ps(script)
	if err != nil {
		return nil, fmt.Errorf("could not read network adapters: %w", err)
	}
	var list []adapter
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("could not read network adapters: %w", err)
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

func apply(b Backup, ip string, port int) error {
	if port != 53 {
		return fmt.Errorf("Windows needs the forwarder on port 53, got %d", port)
	}
	var lines []string
	for _, e := range b.Entries {
		// Both families are set, so a router-provided IPv6 resolver cannot
		// bypass the forwarder (which also listens on ::1).
		lines = append(lines,
			fmt.Sprintf("Set-DnsClientServerAddress -InterfaceIndex %s -ServerAddresses %s", e.Name, quoteList([]string{ip, "::1"})),
		)
	}
	lines = append(lines, "Clear-DnsClientCache")
	return psElevated(strings.Join(lines, "; "))
}

func restore(b Backup) error {
	var lines []string
	for _, e := range b.Entries {
		lines = append(lines, fmt.Sprintf("Set-DnsClientServerAddress -InterfaceIndex %s -ResetServerAddresses", e.Name))
		if len(e.Servers) > 0 {
			lines = append(lines, fmt.Sprintf("Set-DnsClientServerAddress -InterfaceIndex %s -ServerAddresses %s", e.Name, quoteList(e.Servers)))
		}
	}
	lines = append(lines, "Clear-DnsClientCache")
	return psElevated(strings.Join(lines, "; "))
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

func check(ip string) string {
	return ""
}
