package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// TestNoBrowserInTests: the browser opens, except where a test says that it signs in itself.
func TestNoBrowserInTests(t *testing.T) {
	name := map[string]string{"linux": "xdg-open", "darwin": "open"}[runtime.GOOS]
	if name == "" {
		t.Skip("rundll32 is found without PATH")
	}
	dir := t.TempDir()
	said := filepath.Join(dir, "said")
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho \"$1\" > '"+said+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("NETSPLINE_NO_BROWSER", "1")
	openBrowser("https://example.test/a")
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(said); err == nil {
		t.Fatal("it opened")
	}
	t.Setenv("NETSPLINE_NO_BROWSER", "")
	openBrowser("https://example.test/b")
	appWithin(t, "it opens for people", func() bool { b, _ := os.ReadFile(said); return string(b) == "https://example.test/b\n" })
}
