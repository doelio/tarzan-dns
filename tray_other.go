//go:build !darwin

package main

import (
	"runtime"

	"fyne.io/systray"
)

// startTray adds the notification-area icon. It runs its own message loop
// on a dedicated thread, separate from the window's.
func (a *App) startTray() {
	go func() {
		runtime.LockOSThread()
		systray.Run(a.trayReady, func() {})
	}()
}
