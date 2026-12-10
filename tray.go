package main

import (
	_ "embed"
	"fmt"
	"math"
	"runtime"
	"time"

	"fyne.io/systray"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed assets/tray-on.png
var trayOn []byte

//go:embed assets/tray-off.png
var trayOff []byte

//go:embed assets/tray-color.png
var trayColor []byte

// ico wraps a PNG in a single-image ICO container, which is what the
// Windows notification area expects.
func ico(png []byte, size int) []byte {
	n := len(png)
	head := []byte{
		0, 0, 1, 0, 1, 0, // reserved, type icon, one image
		byte(size), byte(size), 0, 0, 1, 0, 32, 0, // w, h, palette, reserved, planes, bpp
		byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24),
		22, 0, 0, 0, // offset of image data
	}
	return append(head, png...)
}

func setTrayIcon(connected bool) {
	switch runtime.GOOS {
	case "darwin":
		// Template images follow the menu bar's light or dark appearance.
		if connected {
			systray.SetTemplateIcon(trayOn, trayOn)
		} else {
			systray.SetTemplateIcon(trayOff, trayOff)
		}
	case "windows":
		systray.SetIcon(ico(trayColor, 128))
	default:
		systray.SetIcon(trayColor)
	}
}

// Tray menu text. Keys: off, on, connect, disconnect, open, quit.
var trayText = map[string][6]string{
	"en": {"Not connected", "Connected", "Connect", "Disconnect", "Open tarzanDNS", "Quit tarzanDNS"},
	"fr": {"Non connecté", "Connecté", "Connecter", "Déconnecter", "Ouvrir tarzanDNS", "Quitter tarzanDNS"},
	"es": {"Sin conexión", "Conectado", "Conectar", "Desconectar", "Abrir tarzanDNS", "Salir de tarzanDNS"},
	"nl": {"Niet verbonden", "Verbonden", "Verbinden", "Verbinding verbreken", "tarzanDNS openen", "tarzanDNS afsluiten"},
	"de": {"Nicht verbunden", "Verbunden", "Verbinden", "Trennen", "tarzanDNS öffnen", "tarzanDNS beenden"},
}

func (a *App) trayStrings() (string, [6]string) {
	a.mu.Lock()
	lang := a.lang
	a.mu.Unlock()
	if t, ok := trayText[lang]; ok {
		return lang, t
	}
	return "en", trayText["en"]
}

// trayReady builds the menu and keeps it in step with the connection.
func (a *App) trayReady() {
	setTrayIcon(false)
	systray.SetTooltip("tarzanDNS")
	mStatus := systray.AddMenuItem("Not connected", "")
	mStatus.Disable()
	mToggle := systray.AddMenuItem("Connect", "")
	systray.AddSeparator()
	mOpen := systray.AddMenuItem("Open tarzanDNS", "")
	mQuit := systray.AddMenuItem("Quit tarzanDNS", "")

	lastLine, lastConnected, lastLang := "", false, ""
	refresh := func() {
		lang, t := a.trayStrings()
		st := a.GetStatus()
		line := t[0]
		if st.Connected {
			line = t[1]
			for _, u := range st.Stats.Upstreams {
				if u.Key == st.Stats.Active {
					line = t[1] + " · " + u.Label
					if u.Ms > 0 {
						line += fmt.Sprintf(" · %d ms", int(math.Round(u.Ms)))
					}
				}
			}
		}
		if line != lastLine {
			mStatus.SetTitle(line)
			systray.SetTooltip("tarzanDNS: " + line)
			lastLine = line
		}
		if st.Connected != lastConnected || lang != lastLang {
			if st.Connected != lastConnected {
				setTrayIcon(st.Connected)
			}
			if st.Connected {
				mToggle.SetTitle(t[3])
			} else {
				mToggle.SetTitle(t[2])
			}
			mOpen.SetTitle(t[4])
			mQuit.SetTitle(t[5])
			lastConnected, lastLang = st.Connected, lang
		}
	}

	go func() {
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-mToggle.ClickedCh:
				if a.GetStatus().Connected {
					a.Disconnect()
				} else if _, err := a.Connect(a.GetSettings()); err != nil {
					// The window explains what went wrong and how to fix it.
					a.ShowWindow()
				}
				refresh()
			case <-mOpen.ClickedCh:
				a.ShowWindow()
			case <-mQuit.ClickedCh:
				a.Disconnect()
				wruntime.Quit(a.ctx)
				return
			case <-tick.C:
				refresh()
			}
		}
	}()
}
