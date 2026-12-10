package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func bundlePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	i := strings.LastIndex(exe, ".app/")
	if i < 0 || strings.Contains(exe, "/AppTranslocation/") {
		return "", ErrManual
	}
	return exe[:i+4], nil
}

// WorkDir is where the download goes: next to the app, so the swap is a
// rename on the same volume.
func WorkDir() (string, error) {
	b, err := bundlePath()
	if err != nil {
		return "", err
	}
	return filepath.Dir(b), nil
}

// Install swaps the running app bundle for the one in the downloaded zip and
// returns the command that starts the new copy once this one has quit.
func Install(zip string) (*exec.Cmd, error) {
	defer os.Remove(zip)
	bundle, err := bundlePath()
	if err != nil {
		return nil, err
	}
	return installAt(zip, bundle)
}

func installAt(zip, bundle string) (*exec.Cmd, error) {
	tmp, err := os.MkdirTemp(filepath.Dir(bundle), ".tarzan-update-")
	if err != nil {
		return nil, ErrManual
	}
	if out, err := exec.Command("/usr/bin/ditto", "-x", "-k", zip, tmp).CombinedOutput(); err != nil {
		os.RemoveAll(tmp)
		return nil, &exec.Error{Name: "ditto: " + strings.TrimSpace(string(out)), Err: err}
	}
	fresh := filepath.Join(tmp, "tarzanDNS.app")
	if _, err := os.Stat(filepath.Join(fresh, "Contents", "MacOS", "tarzanDNS")); err != nil {
		os.RemoveAll(tmp)
		return nil, err
	}
	old := filepath.Join(tmp, "old.app")
	if err := os.Rename(bundle, old); err != nil {
		os.RemoveAll(tmp)
		return nil, ErrManual
	}
	if err := os.Rename(fresh, bundle); err != nil {
		os.Rename(old, bundle) // put the working copy back
		os.RemoveAll(tmp)
		return nil, ErrManual
	}
	// Wait for this process to exit, start the new app, clear the old one.
	script := `sleep 1; /usr/bin/open -n "$1"; rm -rf "$2"`
	return exec.Command("/bin/sh", "-c", script, "sh", bundle, tmp), nil
}

// Cleanup removes leftovers from an earlier update. Nothing to do on macOS.
func Cleanup() {}
