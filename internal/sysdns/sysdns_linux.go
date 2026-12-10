package sysdns

import (
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
)

// Linux support goes through systemd-resolved, which accepts a per-link DNS
// server with a custom port and can undo it with "resolvectl revert".

func resolvectl() (string, error) {
	p, err := exec.LookPath("resolvectl")
	if err != nil {
		return "", errors.New("E_NO_RESOLVED")
	}
	if err := exec.Command("systemctl", "is-active", "--quiet", "systemd-resolved").Run(); err != nil {
		return "", errors.New("E_NO_RESOLVED")
	}
	return p, nil
}

// defaultLinks returns the interfaces that carry a default route.
func defaultLinks() ([]string, error) {
	seen := map[string]bool{}
	var links []string
	for _, fam := range []string{"-4", "-6"} {
		out, err := exec.Command("ip", "-o", fam, "route", "show", "default").Output()
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Fields(l)
			for i := 0; i < len(f)-1; i++ {
				if f[i] == "dev" && !seen[f[i+1]] {
					seen[f[i+1]] = true
					links = append(links, f[i+1])
				}
			}
		}
	}
	if len(links) == 0 {
		return nil, errors.New("no network interface with a default route was found")
	}
	return links, nil
}

func linkServers(link string) []string {
	out, err := exec.Command("resolvectl", "dns", link).Output()
	if err != nil {
		return nil
	}
	s := string(out)
	if i := strings.Index(s, "):"); i >= 0 {
		s = s[i+2:]
	}
	return strings.Fields(s)
}

func snapshot() (Backup, error) {
	if _, err := resolvectl(); err != nil {
		return Backup{}, err
	}
	links, err := defaultLinks()
	if err != nil {
		return Backup{}, err
	}
	b := Backup{OS: "linux"}
	for _, l := range links {
		b.Entries = append(b.Entries, Entry{Name: l, Servers: linkServers(l)})
	}
	return b, nil
}

// run executes the commands directly (polkit may prompt), and if that is
// refused, once more as a single pkexec call.
func run(cmds [][]string) error {
	ok := true
	for _, c := range cmds {
		if exec.Command(c[0], c[1:]...).Run() != nil {
			ok = false
			break
		}
	}
	if ok {
		return nil
	}
	var parts []string
	for _, c := range cmds {
		var q []string
		for _, a := range c {
			q = append(q, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
		}
		parts = append(parts, strings.Join(q, " "))
	}
	if out, err := exec.Command("pkexec", "sh", "-c", strings.Join(parts, " && ")).CombinedOutput(); err != nil {
		_ = out
		return errors.New("E_DENIED")
	}
	return nil
}

func apply(b Backup, ip string, port int) error {
	rc, err := resolvectl()
	if err != nil {
		return err
	}
	server := ip
	if port != 53 {
		server = net.JoinHostPort(ip, fmt.Sprint(port))
	}
	var cmds [][]string
	for _, e := range b.Entries {
		cmds = append(cmds,
			[]string{rc, "dns", e.Name, server},
			[]string{rc, "domain", e.Name, "~."},
			[]string{rc, "default-route", e.Name, "true"},
		)
	}
	cmds = append(cmds, []string{rc, "flush-caches"})
	return run(cmds)
}

func restore(b Backup) error {
	rc, err := resolvectl()
	if err != nil {
		return err
	}
	var cmds [][]string
	for _, e := range b.Entries {
		cmds = append(cmds, []string{rc, "revert", e.Name})
	}
	cmds = append(cmds, []string{rc, "flush-caches"})
	return run(cmds)
}

func originalServers() []string {
	var out []string
	if b, ok := loadBackup(); ok {
		for _, e := range b.Entries {
			out = append(out, e.Servers...)
		}
	} else if links, err := defaultLinks(); err == nil {
		for _, l := range links {
			out = append(out, linkServers(l)...)
		}
	}
	return usable(out)
}

func check(ip string) string {
	return ""
}
