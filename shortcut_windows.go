package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// ensureShortcut puts tarzanDNS in the Start menu, pointing at wherever this
// executable is. The download is a bare .exe: without a shortcut Windows
// search does not find it by name. Scoop makes its own shortcut.
func ensureShortcut() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	low := strings.ToLower(exe)
	if strings.Contains(low, `\scoop\`) || strings.HasPrefix(low, strings.ToLower(os.TempDir())) {
		return
	}
	appdata := os.Getenv("APPDATA")
	if appdata == "" {
		return
	}
	link := filepath.Join(appdata, "Microsoft", "Windows", "Start Menu", "Programs", "tarzanDNS.lnk")

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		return
	}
	defer ole.CoUninitialize()
	unknown, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return
	}
	defer unknown.Release()
	shell, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return
	}
	defer shell.Release()
	v, err := oleutil.CallMethod(shell, "CreateShortcut", link)
	if err != nil {
		return
	}
	sc := v.ToIDispatch()
	defer sc.Release()
	if cur, err := oleutil.GetProperty(sc, "TargetPath"); err == nil && strings.EqualFold(cur.ToString(), exe) {
		return
	}
	oleutil.PutProperty(sc, "TargetPath", exe)
	oleutil.PutProperty(sc, "WorkingDirectory", filepath.Dir(exe))
	oleutil.PutProperty(sc, "Description", "tarzanDNS")
	oleutil.CallMethod(sc, "Save")
}
