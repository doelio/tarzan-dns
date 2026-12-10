package main

import (
	"embed"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend
var embedded embed.FS

func main() {
	assets, err := fs.Sub(embedded, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	app := NewApp()

	// Restore the system resolver if the process is told to stop.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		app.Disconnect()
		os.Exit(0)
	}()

	err = wails.Run(&options.App{
		Title:     "tarzanDNS",
		Width:     860,
		Height:    580,
		MinWidth:  720,
		MinHeight: 480,
		// The window is see-through where the page is; each platform's own
		// window material shows behind the left pane.
		BackgroundColour:  &options.RGBA{R: 0, G: 0, B: 0, A: 0},
		AssetServer:       &assetserver.Options{Assets: assets},
		OnStartup:         app.startup,
		OnShutdown:        app.shutdown,
		Bind:              []interface{}{app},
		HideWindowOnClose: true, // keeps running in the menu bar or tray
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "eu.tarzandns.app",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { app.ShowWindow() },
		},
		Mac: &mac.Options{
			TitleBar:             mac.TitleBarHiddenInset(),
			Appearance:           mac.NSAppearanceNameDarkAqua,
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			About:                &mac.AboutInfo{Title: "tarzanDNS", Message: "Encrypted DNS through European resolvers."},
		},
		Windows: &windows.Options{
			Theme:                windows.Dark,
			BackdropType:         windows.Mica,
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
		},
		Linux: &linux.Options{ProgramName: "tarzanDNS"},
	})
	if err != nil {
		log.Fatal(err)
	}
}
