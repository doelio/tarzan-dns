// Package sysdns points the operating system's resolver at the local
// forwarder and puts the previous settings back afterwards.
//
// The previous settings are written to a backup file before anything is
// changed, so they can be restored after a crash or forced quit.
package sysdns

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Backup records what each network interface or service used before.
type Backup struct {
	OS      string  `json:"os"`
	Entries []Entry `json:"entries"`
}

type Entry struct {
	// Name is the network service (macOS), interface index (Windows) or
	// interface name (Linux).
	Name    string   `json:"name"`
	Servers []string `json:"servers"` // empty means automatic (DHCP)
	Extra   []string `json:"extra,omitempty"`
}

func backupPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "tarzanDNS")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "dns-backup.json"), nil
}

func saveBackup(b Backup) error {
	p, err := backupPath()
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(b, "", "  ")
	return os.WriteFile(p, data, 0o600)
}

func loadBackup() (Backup, bool) {
	var b Backup
	p, err := backupPath()
	if err != nil {
		return b, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return b, false
	}
	if json.Unmarshal(data, &b) != nil {
		return b, false
	}
	return b, true
}

func clearBackup() {
	if p, err := backupPath(); err == nil {
		os.Remove(p)
	}
}

// Pending reports whether a backup exists, meaning the system resolver may
// still point at tarzanDNS from an earlier run.
func Pending() bool {
	_, ok := loadBackup()
	return ok
}

// Apply points the system resolver at ip:port. An existing backup is kept,
// because it holds the user's real settings rather than ours.
func Apply(ip string, port int) error {
	if _, ok := loadBackup(); !ok {
		b, err := snapshot()
		if err != nil {
			return err
		}
		// A forwarder's address among the saved servers means an earlier
		// run ended without its backup. Putting it back would leave the
		// computer asking a forwarder that has stopped.
		for i := range b.Entries {
			b.Entries[i].Servers = notLocal(b.Entries[i].Servers)
			b.Entries[i].Extra = notLocal(b.Entries[i].Extra)
		}
		if err := saveBackup(b); err != nil {
			return err
		}
	}
	b, _ := loadBackup()
	if err := apply(b, ip, port); err != nil {
		// Leave nothing half-applied.
		restore(b)
		clearBackup()
		return err
	}
	return nil
}

// Restore puts the backed-up settings back. It is a no-op without a backup.
//
// dead, if not nil, is asked about each entry's saved servers. An entry whose
// servers no longer answer is put back as automatic instead, so that leaving
// tarzanDNS does not leave the computer on a resolver that has been switched
// off. The servers given up on are returned.
func Restore(dead func(servers []string) bool) ([]string, error) {
	b, ok := loadBackup()
	if !ok {
		return nil, nil
	}
	var dropped []string
	if dead != nil {
		for i, e := range b.Entries {
			if len(e.Servers) > 0 && dead(e.Servers) {
				dropped = append(dropped, e.Servers...)
				b.Entries[i].Servers = nil
			}
		}
	}
	if err := restore(b); err != nil {
		return nil, err
	}
	clearBackup()
	return dropped, nil
}

// OriginalServers lists the resolvers in use before tarzanDNS took over, for
// bootstrap lookups. It may be empty.
func OriginalServers() []string {
	return originalServers()
}

// Check returns a warning if something else still overrides the system
// resolver after Apply, or an empty string if all is well.
func Check(ip string) string {
	return check(ip)
}
