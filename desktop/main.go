//go:build !server

package main

import (
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"os"

	"github.com/djblackett/bootdev-hackathon/desktop/bridge"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed out/app.js ui/index.html ui/style.css
var files embed.FS

// The measurement build replaces these before main runs, see measure.go.
var (
	script  = func() (fs.FS, string) { return files, "out/app.js" }
	options = func(*application.Options, *application.WebviewWindowOptions) {}
	pick    = func() (string, error) {
		return application.Get().Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).PromptForSingleSelection()
	}
)

func serveAsset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.Path {
	case "/":
		http.ServeFileFS(w, r, files, "ui/index.html")
	case "/style.css":
		http.ServeFileFS(w, r, files, "ui/style.css")
	case "/app.js":
		from, name := script()
		http.ServeFileFS(w, r, from, name)
	default:
		http.NotFound(w, r)
	}
}

func main() {
	engine.WorkerMain()
	os.Unsetenv("FRONTEND_DEVSERVER_URL")

	app := application.Options{Name: "File review", Logger: slog.New(slog.DiscardHandler),
		Services: []application.Service{application.NewService(bridge.New(pick))},
		Assets:   application.AssetOptions{Handler: http.HandlerFunc(serveAsset)}}
	window := application.WebviewWindowOptions{Title: "File review", Width: 1180, Height: 760, MinWidth: 640, MinHeight: 440, URL: "/"}
	options(&app, &window)
	program := application.New(app)
	program.Window.NewWithOptions(window)
	if program.Run() != nil {
		os.Exit(1)
	}
}
