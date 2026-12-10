package main

/*
#cgo LDFLAGS: -framework Foundation
void tarzanRunOnMain(void);
*/
import "C"

import "fyne.io/systray"

var trayStart func()

//export tarzanTrayStart
func tarzanTrayStart() {
	if trayStart != nil {
		trayStart()
	}
}

// startTray adds the menu bar item. AppKit requires that on the main thread,
// which Wails owns, so the start call is queued there.
func (a *App) startTray() {
	trayStart, _ = systray.RunWithExternalLoop(a.trayReady, func() {})
	C.tarzanRunOnMain()
}
