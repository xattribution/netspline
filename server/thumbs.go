package main

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The small pictures view.go has made, kept under the state folder.

// serveCachedThumb serves a cached thumbnail if there is one (answering 304 when the
// browser's copy is current) and marks it as recently used.
func serveCachedThumb(w http.ResponseWriter, r *http.Request, cache string) bool {
	f, err := os.Open(cache)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	if time.Since(fi.ModTime()) > 7*24*time.Hour { // at most one touch a week per thumbnail
		t := time.Now()
		_ = os.Chtimes(cache, t, t)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "", fi.ModTime(), f)
	return true
}

// pruneThumbs deletes thumbnails not used for maxAge (their file changed, was deleted,
// or nobody looked at it) and temp files from interrupted writes.
func (a *App) pruneThumbs(maxAge time.Duration) {
	cut := time.Now().Add(-maxAge)
	tmpCut := time.Now().Add(-time.Hour)
	_ = filepath.WalkDir(filepath.Join(a.cfg.StateDir, "thumbs"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().Before(cut) || (strings.HasPrefix(d.Name(), ".tmp-") && info.ModTime().Before(tmpCut)) {
			_ = os.Remove(p)
		}
		return nil
	})
}

func (a *App) saveThumb(cache string, data []byte) {
	if err := os.MkdirAll(filepath.Dir(cache), 0o750); err == nil {
		if tmp, err := os.CreateTemp(filepath.Dir(cache), ".tmp-*"); err == nil {
			_, werr := tmp.Write(data)
			if cerr := tmp.Close(); werr == nil && cerr == nil {
				_ = os.Rename(tmp.Name(), cache)
			} else {
				_ = os.Remove(tmp.Name())
			}
		}
	}
}
