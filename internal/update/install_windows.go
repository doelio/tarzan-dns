package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func WorkDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

// Install replaces the running executable. Windows allows renaming a running
// program but not overwriting it, so the old one is moved aside first.
func Install(fresh string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		os.Remove(fresh)
		return nil, err
	}
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		os.Remove(fresh)
		return nil, ErrManual
	}
	if err := os.Rename(fresh, exe); err != nil {
		os.Rename(old, exe)
		os.Remove(fresh)
		return nil, ErrManual
	}
	cmd := exec.Command("cmd", "/c", "timeout /t 1 /nobreak >nul & start \"\" \""+exe+"\"")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd, nil
}

// Cleanup removes the previous executable left behind by an update.
func Cleanup() {
	if exe, err := os.Executable(); err == nil {
		os.Remove(exe + ".old")
	}
}
