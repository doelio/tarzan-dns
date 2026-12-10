package update

import (
	"os"
	"os/exec"
	"path/filepath"
)

func WorkDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	return filepath.Dir(exe), nil
}

// Install replaces the running binary in place. A copy installed from the
// .deb lives in /usr/bin and is not writable; that reports ErrManual.
func Install(fresh string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		os.Remove(fresh)
		return nil, err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	if err := os.Chmod(fresh, 0o755); err != nil {
		os.Remove(fresh)
		return nil, err
	}
	if err := os.Rename(fresh, exe); err != nil {
		os.Remove(fresh)
		return nil, ErrManual
	}
	return exec.Command("/bin/sh", "-c", `sleep 1; exec "$1"`, "sh", exe), nil
}

func Cleanup() {}
