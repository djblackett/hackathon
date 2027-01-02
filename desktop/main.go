//go:build !server

package main

import (
	"bytes"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/djblackett/bootdev-hackathon/desktop/bridge"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed out/app.js ui/index.html ui/style.css
var files embed.FS

// The measurement build replaces these before main runs, see measure.go.
var (
	script  = func() (fs.FS, string) { return files, "out/app.js" }
	options = func(*application.Options, *application.WebviewWindowOptions) {}
	pick    = func() (string, error) { return folder("Open the folder of an existing analysis", false) }
	source  = func() (string, error) { return folder("Choose a folder to analyse", false) }
	place   = func() (string, error) { return folder("Choose where results are kept", true) }
)

// folder asks with the dialog of the system. Choosing opens no file in it.
func folder(title string, new bool) (string, error) {
	return application.Get().Dialog.OpenFile().SetTitle(title).CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(new).PromptForSingleSelection()
}

func serveAsset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.Path {
	case "/":
		// With the choice of the person in it, so that the page never appears in
		// other colours first. It is one of three words.
		page, _ := files.ReadFile("ui/index.html")
		if c := chosen(); c == "light" || c == "dark" {
			page = bytes.Replace(page, []byte(`<html lang="en">`), []byte(`<html lang="en" data-theme="`+c+`">`), 1)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page)
	case "/style.css":
		http.ServeFileFS(w, r, files, "ui/style.css")
	case "/app.js":
		from, name := script()
		http.ServeFileFS(w, r, from, name)
	default:
		http.NotFound(w, r)
	}
}

// profile is where WebView2 keeps what it stores. Its default folder is in the
// part of a Windows profile that companies copy to a server. This is no promise
// about what WebView2 writes there, see docs/privacy-architecture.md.
func profile() string {
	dir := os.Getenv("LOCALAPPDATA")
	if runtime.GOOS != "windows" || !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Join(dir, "File review", "WebView2")
}

// library is where results are kept that nobody gave another place. On Windows
// it is beside the profile, in the part that companies don't copy to a server.
func library() engine.Library {
	if p := profile(); p != "" {
		return engine.Library{Dir: filepath.Dir(p)}
	}
	if dir := os.Getenv("XDG_DATA_HOME"); runtime.GOOS == "linux" && filepath.IsAbs(dir) {
		return engine.Library{Dir: filepath.Join(dir, "file-review")}
	}
	if home, err := os.UserHomeDir(); runtime.GOOS == "linux" && err == nil {
		return engine.Library{Dir: filepath.Join(home, ".local", "share", "file-review")}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir() // never a path that depends on where the program was started
	}
	return engine.Library{Dir: filepath.Join(dir, "File review")}
}

// demo is the folder with made-up files beside the program. A development build
// that comes without it offers none.
func demo() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "Demo")
}

// denied refuses every permission that a page can ask for, without a question.
func denied() map[application.CoreWebView2PermissionKind]application.CoreWebView2PermissionState {
	all := map[application.CoreWebView2PermissionKind]application.CoreWebView2PermissionState{}
	for kind := application.CoreWebView2PermissionKindUnknownPermission; kind <= application.CoreWebView2PermissionKindClipboardRead; kind++ {
		all[kind] = application.CoreWebView2PermissionStateDeny
	}
	return all
}

func main() {
	engine.WorkerMain()
	if runtime.GOOS == "windows" {
		engine.ReadWith("ReviewReader.exe") // see desktop/reader
	}
	os.Unsetenv("FRONTEND_DEVSERVER_URL")

	style, _ := bridge.LoadInterface(library().Dir)
	appearance.Store(style.Appearance)
	review := bridge.New(func() (string, error) { return pick() })
	desk := bridge.NewDesk(review, engine.New(engine.Models{}), library(), bridge.Dialogs{
		Source: func() (string, error) { return source() }, Place: func() (string, error) { return place() },
		Quit: func() { application.Get().Quit() }, Demo: demo(), Appearance: wear})
	app := application.Options{Name: "File review", Logger: slog.New(slog.DiscardHandler),
		Windows:  application.WindowsOptions{WebviewUserDataPath: profile()},
		Services: []application.Service{application.NewService(review), application.NewService(desk)},
		Assets:   application.AssetOptions{Handler: http.HandlerFunc(serveAsset)}}
	window := application.WebviewWindowOptions{Title: "File review", Width: 1180, Height: 760, MinWidth: 640, MinHeight: 440, URL: "/",
		// The page needs none of this. The menu offers to print and to save.
		DefaultContextMenuDisabled: true,
		ZoomControlEnabled:         true, // Ctrl and the wheel; the page handles the keys
		Windows:                    application.WindowsWindow{Permissions: denied()}}
	dress(&window)
	options(&app, &window)
	program := application.New(app)
	follow(program)
	// While an analysis runs, the page asks first. See bridge.MayClose.
	program.Window.NewWithOptions(window).RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !bridge.MayClose(desk) {
			e.Cancel()
		}
	})
	if program.Run() != nil {
		os.Exit(1)
	}
}
