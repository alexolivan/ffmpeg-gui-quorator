package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIcon []byte

func main() {
	app, err := NewApp()
	if err != nil {
		log.Fatalf("failed to initialize quorator desktop: %v", err)
	}

	err = wails.Run(&options.App{
		Title:     "FFMPEG-GUI Quorator",
		Width:     980,
		Height:    680,
		MinWidth:  780,
		MinHeight: 540,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 5, G: 5, B: 5, A: 1},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind: []any{
			app,
		},
		Linux: &linux.Options{
			Icon:             appIcon,
			ProgramName:      "ffmpeg-gui-quorator",
			WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand,
		},
	})
	if err != nil {
		log.Fatalf("wails runtime error: %v", err)
	}
}
