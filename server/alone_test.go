package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A server without accounts gives everyone the same app: signed in as before, with their own
// folders, and nothing that needs an account.
func TestAppWithoutAccounts(t *testing.T) {
	h := newHostEnv(t, "Music", "Photos")
	h.user("ben", true)
	ann := h.user("ann", false, "Photos")
	b, a := h.browser("192.168.5.7").login(homeURL, "ben"), h.browser("192.168.5.8").login(homeURL, "ann")
	var link Share
	b.want(200, "POST", homeURL+"/api/shares", map[string]any{"path": "Photos"}).into(t, &link)
	h.stop()
	t.Setenv("NETSPLINE_SERVE_CONNECT", "")
	h.start()

	if g := b.want(200, "GET", homeURL+"/?view=settings", nil); !strings.Contains(g.body, "/app/main.js") {
		t.Fatal(g.body)
	}
	b.want(200, "GET", homeURL+"/app/main.js", nil)
	var x, y struct {
		Host struct {
			User, Trouble     string
			Admin, Alone      bool
			Folders           []sharedFolder
			AI, Ways, Account any
		}
		Devices []struct {
			ID, Name, Link string
			This           bool
			Total          int64
		}
		Account struct {
			URL     string
			Manager bool
		}
		Server struct{ Address, Help string }
	}
	b.want(200, "GET", homeURL+"/api/app/state", nil).into(t, &x)
	a.want(200, "GET", homeURL+"/api/app/state", nil).into(t, &y)
	if !x.Host.Alone || !x.Host.Admin || x.Host.Trouble != "" || len(x.Host.Folders) != 2 || x.Host.AI != nil || x.Account.URL != "" || x.Account.Manager || x.Server.Address != "" {
		t.Fatalf("%+v", x)
	}
	if len(x.Devices) != 1 || x.Devices[0].ID != "this" || !x.Devices[0].This || x.Devices[0].Name != "NAS" || x.Devices[0].Total == 0 {
		t.Fatalf("%+v", x.Devices)
	}
	if y.Host.User != "ann" || y.Host.Admin || len(y.Host.Folders) != 1 || y.Host.Folders[0].Path != "" || y.Devices[0].Total != 0 {
		t.Fatalf("%+v", y)
	}

	// files here, by the name the page has for this server; hers only as far as she may
	b.want(200, "GET", homeURL+"/api/peer/this/api/ls?path=Music", nil)
	a.want(403, "GET", homeURL+"/api/peer/this/api/ls?path=Music", nil)
	a.want(404, "GET", homeURL+"/api/peer/this/api/settings", nil)
	b.want(404, "GET", homeURL+"/api/peer/other/api/ls?path=", nil)
	if g := a.want(200, "GET", homeURL+"/api/app/search?q=music", nil); strings.Contains(g.body, "in Music") {
		t.Fatal(g.body)
	}
	a.want(404, "POST", homeURL+"/api/app/copy", map[string]any{"from": map[string]string{"path": "Music/in Music.txt"}, "to": map[string]string{"path": "Photos/x.txt"}})
	b.want(200, "POST", homeURL+"/api/app/copy", map[string]any{"from": map[string]string{"device": "this", "path": "Music/in Music.txt"}, "to": map[string]string{"device": "this", "path": "Photos/copy.txt"}})
	if err := soon(func() error { _, err := os.Stat(h.lib("Photos/copy.txt")); return err }); err != nil {
		t.Fatal(err)
	}
	var to Share
	b.want(200, "POST", homeURL+"/api/shares", map[string]any{"mode": "drop", "path": "Music"}).into(t, &to)
	if to.Path != "Music" || to.Outside {
		t.Fatal(to)
	}
	if g := h.browser("203.0.113.9").want(200, "GET", shareURL+"/s/"+link.ID, nil); !strings.Contains(g.body, "/assets/page.css") {
		t.Fatal(g.body)
	}

	// what belongs to accounts isn't there, and neither is any of this from outside
	for _, p := range []string{"/api/signin", "/api/ai", "/api/mail", "/api/app/tailscale", "/api/app/joins/x"} {
		b.want(404, "GET", homeURL+p, nil)
	}
	for _, p := range []string{"/", "/app/main.js", "/api/app/state", "/api/app/events"} {
		b.want(404, "GET", shareURL+p, nil)
	}
	h.browser("192.168.5.9").want(401, "GET", homeURL+"/api/app/state", nil)

	// a new name, and someone who is turned off while a page of theirs listens
	a.want(403, "PATCH", homeURL+"/api/app/device", map[string]string{"name": "Mine"})
	b.want(200, "PATCH", homeURL+"/api/app/device", map[string]string{"name": "Atlas"})
	if a.devices(homeURL).Devices[0].Name != "Atlas" {
		t.Fatal("not renamed for her")
	}
	life := h.a.aloneFor(ann.ID).life
	b.want(200, "PATCH", strings.Replace(h.resetURL(ann), netURL, homeURL, 1), map[string]any{"disabled": true})
	select {
	case <-life.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("her pages still listen")
	}
	a.want(401, "GET", homeURL+"/api/app/state", nil)

	// it gets its address later: the same people, with accounts now
	h.stop()
	t.Setenv("NETSPLINE_SERVE_CONNECT", netURL)
	h.start()
	if s := b.devices(homeURL); len(s.Devices) != 1 || s.Devices[0].ID == "this" || s.Devices[0].Name != "Atlas" {
		t.Fatalf("%+v", s)
	}
}

// A copy that ran when the server stopped goes on, also when the server has an address by then.
func TestCopyGoesOnWithoutAccounts(t *testing.T) {
	h := newHostEnv(t, "Music", "Photos")
	ben := h.user("ben", true)
	row := func(id, to string) {
		_, err := h.a.st.exec(`INSERT INTO copies(id,user_id,me,from_dev,from_path,to_dev,to_path,started) VALUES(?,?,'','','Music/in Music.txt','',?,?)`, id, ben.ID, to, now())
		if err != nil {
			t.Fatal(err)
		}
	}
	there := func(p string) {
		t.Helper()
		if err := soon(func() error { _, err := os.Stat(h.lib(p)); return err }); err != nil {
			t.Fatal(err)
		}
	}
	row("one", "Photos/one.txt")
	h.stop()
	t.Setenv("NETSPLINE_SERVE_CONNECT", "")
	h.start()
	there("Photos/one.txt")
	row("two", "Photos/two.txt")
	// one of the account it was on waits until that is there again
	_, _ = h.a.st.exec(`INSERT INTO copies(id,user_id,me,from_dev,from_path,to_dev,to_path,started,paused) VALUES('far',?,'someone','pc','a','','Photos/a',?,1)`, ben.ID, now())
	h.a.aloneFor(ben.ID)
	var n int
	if _ = h.a.st.db.QueryRow(`SELECT count(*) FROM copies WHERE id='far'`).Scan(&n); n != 1 {
		t.Fatal("dropped")
	}
	h.stop()
	t.Setenv("NETSPLINE_SERVE_CONNECT", netURL)
	h.start()
	there("Photos/two.txt")
}
