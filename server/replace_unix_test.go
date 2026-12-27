//go:build unix

package main

import "os/exec"

func ownConsole(*exec.Cmd) {}
