//go:build inspect && !measure && !server

// This build lets native/window.mjs look at the real window: WebView2 listens on
// the port of this computer in REVIEW_INSPECT_PORT. Everything else is the
// release. Use made-up files only, and never hand this build to anybody.
package main

import (
	"os"
	"regexp"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func init() {
	options = func(a *application.Options, _ *application.WebviewWindowOptions) {
		if port := os.Getenv("REVIEW_INSPECT_PORT"); regexp.MustCompile(`^[0-9]{4,5}$`).MatchString(port) {
			a.Windows.AdditionalBrowserArgs = append(a.Windows.AdditionalBrowserArgs, "--remote-debugging-port="+port, "--remote-debugging-address=127.0.0.1")
		}
	}
}
