package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"netspline/internal/kept"
)

// A state folder from 0.1.4 goes on with the files it has, which proxies and an older version
// look for. A new one gets today's names.
func TestStateFolderFromBefore(t *testing.T) {
	dir := t.TempDir()
	old, now := filepath.Join(dir, "burrow.db"), filepath.Join(dir, "netspline.db")
	if databaseFile(dir) != now {
		t.Fatal("a new folder gets", databaseFile(dir))
	}
	s, err := openStore(old)
	if err != nil {
		t.Fatal(err)
	}
	s.set("hello", "from before")
	_ = s.db.Close()
	if s, err = openStore(databaseFile(dir)); err != nil || s.get("hello") != "from before" {
		t.Fatal("the database that was there isn't used", err)
	}
	_ = s.db.Close()
	// someone who went back from a new folder has an empty old one next to it
	if err := os.WriteFile(now, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if databaseFile(dir) != now {
		t.Fatal("the new one counts when both are there")
	}

	tls := filepath.Join(dir, "tls")
	if err := writeSelfSigned(filepath.Join(tls, "burrow.crt"), filepath.Join(tls, "burrow.key")); err != nil {
		t.Fatal(err)
	}
	c, err := newCertSource(Config{StateDir: dir})
	if err != nil || c.certFile != filepath.Join(tls, "burrow.crt") {
		t.Fatal("another certificate than proxies and devices know", err)
	}
	if _, err := os.Stat(filepath.Join(tls, "netspline.crt")); err == nil {
		t.Fatal("two certificates")
	}
}

// Pages and scripts from before send the header they know, and it goes on counting.
func TestHeaderFromBefore(t *testing.T) {
	e := setup(t)
	for h, want := range map[string]int{"X-Netspline": 200, kept.Header: 200, "X-Other": 403} {
		r, _ := http.NewRequest("POST", e.srv.URL+"/api/rescan", nil)
		r.Header.Set(h, "1")
		res, err := e.c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: %d, not %d", h, res.StatusCode, want)
		}
	}
}

// Hidden files of both names stay out of sight, whatever their letters look like.
func TestHiddenNames(t *testing.T) {
	a := &App{idx: &Indexer{}}
	for _, n := range []string{".burrow-part-x", ".netspline-part-x", ".Burrow-trash", ".NETSPLINE-trash"} {
		if !a.idx.excluded(n) || a.validName(n) == nil {
			t.Error(n)
		}
	}
	if a.idx.excluded("burrow-part-x") || a.idx.excluded(".netspline") {
		t.Error("too much is hidden")
	}
}
