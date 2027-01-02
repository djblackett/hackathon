//go:build !server

package main

import (
	"runtime"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The frame of the window belongs to the system and follows the appearance that
// the page shows. The page does the rest by itself, see ui/style.css.
var appearance atomic.Value // system, light or dark

func chosen() string {
	s, _ := appearance.Load().(string)
	return s
}

func dark() bool { return chosen() == "dark" || chosen() != "light" && systemDark() }

// wear makes the frame agree with a choice, at once.
func wear(choice string) {
	appearance.Store(choice)
	if app := application.Get(); app != nil {
		for _, w := range app.Window.GetAll() {
			application.InvokeAsync(func() { frame(w.NativeWindow(), dark()) })
		}
	}
}

// dress prepares the window before it is made, so that nothing bright flashes.
func dress(w *application.WebviewWindowOptions) {
	w.BackgroundColour, w.Windows.Theme = application.NewRGB(243, 245, 247), application.Light
	if dark() {
		w.BackgroundColour, w.Windows.Theme = application.NewRGB(24, 26, 29), application.Dark
	}
}

// follow keeps the frame right while the system changes its own appearance.
func follow(app *application.App) {
	if runtime.GOOS == "windows" {
		app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) { wear(chosen()) })
	}
}
