package main

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// ownConsole starts it as the desktop app does.
func ownConsole(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
