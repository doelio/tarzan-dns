package sysdns

import (
	"errors"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strings"
)

const networksetup = "/usr/sbin/networksetup"

var orderLine = regexp.MustCompile(`^\((\d+)\)\s+(.+)$`)
var deviceLine = regexp.MustCompile(`Device:\s*([^)\s]*)\)`)

// services returns the enabled network services backed by a real interface
// (Wi-Fi, Ethernet, docks). VPN and tunnel services are left alone.
func services() ([]string, error) {
	out, err := exec.Command(networksetup, "-listnetworkserviceorder").Output()
	if err != nil {
		return nil, fmt.Errorf("networksetup: %w", err)
	}
	var names []string
	lines := strings.Split(string(out), "\n")
	for i := 0; i < len(lines)-1; i++ {
		m := orderLine.FindStringSubmatch(strings.TrimSpace(lines[i]))
		if m == nil {
			continue // disabled services are listed as "(*) name"
		}
		d := deviceLine.FindStringSubmatch(lines[i+1])
		if d == nil {
			continue
		}
		if strings.HasPrefix(d[1], "en") || strings.HasPrefix(d[1], "bridge") {
			names = append(names, m[2])
		}
	}
	if len(names) == 0 {
		return nil, errors.New("no network services found")
	}
	return names, nil
}

func getServers(service string) []string {
	out, err := exec.Command(networksetup, "-getdnsservers", service).Output()
	if err != nil {
		return nil
	}
	var servers []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if net.ParseIP(strings.TrimSpace(l)) != nil {
			servers = append(servers, strings.TrimSpace(l))
		}
	}
	return servers // nil when the service uses DHCP-provided servers
}

func snapshot() (Backup, error) {
	names, err := services()
	if err != nil {
		return Backup{}, err
	}
	b := Backup{OS: "darwin"}
	for _, n := range names {
		b.Entries = append(b.Entries, Entry{Name: n, Servers: getServers(n)})
	}
	return b, nil
}

func setAll(want map[string][]string) error {
	var cmds [][]string
	for svc, servers := range want {
		args := []string{"-setdnsservers", svc}
		if len(servers) == 0 {
			args = append(args, "Empty")
		} else {
			args = append(args, servers...)
		}
		cmds = append(cmds, args)
	}
	// Admin accounts can usually change this without a prompt.
	for _, c := range cmds {
		exec.Command(networksetup, c...).Run()
	}
	if applied(want) {
		return nil
	}
	// Otherwise ask once, through the system's own password dialog.
	var parts []string
	for _, c := range cmds {
		q := []string{networksetup}
		for _, a := range c {
			q = append(q, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
		}
		parts = append(parts, strings.Join(q, " "))
	}
	script := strings.Join(parts, " ; ")
	script = strings.ReplaceAll(script, `\`, `\\`)
	script = strings.ReplaceAll(script, `"`, `\"`)
	osa := fmt.Sprintf(`do shell script "%s" with prompt "tarzanDNS needs permission to change your DNS settings." with administrator privileges`, script)
	if out, err := exec.Command("/usr/bin/osascript", "-e", osa).CombinedOutput(); err != nil {
		_ = out
		return errors.New("E_DENIED")
	}
	if !applied(want) {
		return errors.New("DNS settings did not change")
	}
	return nil
}

func applied(want map[string][]string) bool {
	for svc, servers := range want {
		if strings.Join(getServers(svc), ",") != strings.Join(servers, ",") {
			return false
		}
	}
	return true
}

func apply(b Backup, ip string, port int) error {
	if port != 53 {
		return fmt.Errorf("macOS needs the forwarder on port 53, got %d", port)
	}
	want := map[string][]string{}
	for _, e := range b.Entries {
		want[e.Name] = []string{ip}
	}
	if err := setAll(want); err != nil {
		return err
	}
	exec.Command("/usr/bin/dscacheutil", "-flushcache").Run()
	return nil
}

func restore(b Backup) error {
	want := map[string][]string{}
	for _, e := range b.Entries {
		want[e.Name] = e.Servers
	}
	err := setAll(want)
	exec.Command("/usr/bin/dscacheutil", "-flushcache").Run()
	return err
}

var nameserverLine = regexp.MustCompile(`nameserver\[\d+\]\s*:\s*(\S+)`)

// effective returns the name servers of the primary resolver, as the system
// actually uses them (which a VPN may have overridden).
func effective() []string {
	out, err := exec.Command("/usr/sbin/scutil", "--dns").Output()
	if err != nil {
		return nil
	}
	var servers []string
	inFirst := false
	for _, l := range strings.Split(string(out), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "resolver #") {
			if inFirst {
				break
			}
			inFirst = t == "resolver #1"
			continue
		}
		if inFirst {
			if m := nameserverLine.FindStringSubmatch(t); m != nil {
				servers = append(servers, m[1])
			}
		}
	}
	return servers
}

func originalServers() []string {
	var out []string
	if b, ok := loadBackup(); ok {
		for _, e := range b.Entries {
			out = append(out, e.Servers...)
		}
	}
	for _, s := range effective() {
		if i := strings.Index(s, "%"); i >= 0 {
			continue // link-local with scope; not usable as plain host
		}
		out = append(out, s)
	}
	return usable(out)
}

func check(ip string) string {
	eff := effective()
	if len(eff) > 0 && eff[0] != ip {
		return "W_OVERRIDE|" + eff[0]
	}
	return ""
}
