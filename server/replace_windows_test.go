package main

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// ownConsole starts it as the desktop app does. The test can run with Ctrl+C switched off, as
// GitHub's runner starts things, and what it starts would get that from it. An app that
// someone opened hasn't.
func ownConsole(c *exec.Cmd) {
	if os.Getenv("NETSPLINE_TEST_CTRL") != "asis" {
		_, _, _ = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler").Call(0, 0)
	}
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
