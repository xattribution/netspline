//go:build !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// frame: elsewhere the window has the system's title bar.
func frame(*application.Options, *application.WebviewWindowOptions) {}

const frameButtons = ""
