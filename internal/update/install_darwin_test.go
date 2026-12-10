package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Swaps a stand-in app bundle for the contents of a zip, as an update does.
func TestInstallSwapsBundle(t *testing.T) {
	dir := t.TempDir()
	mk := func(root, marker string) string {
		b := filepath.Join(root, "tarzanDNS.app")
		os.MkdirAll(filepath.Join(b, "Contents", "MacOS"), 0o755)
		os.WriteFile(filepath.Join(b, "Contents", "MacOS", "tarzanDNS"), []byte(marker), 0o755)
		return b
	}
	installed := mk(filepath.Join(dir, "Applications"), "old")
	src := mk(filepath.Join(dir, "src"), "new")
	zip := filepath.Join(dir, "update.zip")
	if out, err := exec.Command("/usr/bin/ditto", "-c", "-k", "--keepParent", src, zip).CombinedOutput(); err != nil {
		t.Fatalf("zip: %v %s", err, out)
	}
	cmd, err := installAt(zip, installed)
	if err != nil {
		t.Fatal(err)
	}
	if cmd == nil {
		t.Fatal("no relaunch command")
	}
	got, _ := os.ReadFile(filepath.Join(installed, "Contents", "MacOS", "tarzanDNS"))
	if string(got) != "new" {
		t.Errorf("bundle holds %q after install, want new", got)
	}
}
