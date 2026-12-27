package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// notHome takes the PC's address at home from what the laptop knows, or puts it back, as if the
// PC's firewall closed and opened: nothing tells the laptop of it.
func notHome(t *testing.T, laptop *device, p *peer, line *badLine) (back func()) {
	t.Helper()
	c := laptop.n.a.acct
	was := line.ln.Addr().String()
	c.mu.Lock()
	addrs := c.devices[p.id].P.LAN
	c.devices[p.id].P.LAN = []string{"https://127.0.0.1:1"}
	c.mu.Unlock()
	if len(addrs) == 0 || !strings.Contains(strings.Join(addrs, " "), was) {
		t.Fatal(addrs, was)
	}
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.devices[p.id].P.LAN = addrs
	}
}

// The app reads the state only when it hears that something changed. So with a screen open
// the home network has to be looked for without anyone asking.
func TestOpenScreenFindsHome(t *testing.T) {
	pc, laptop, line := twoDevices(t, 0)
	c := laptop.n.a.acct
	p, err := c.peer(pc.id())
	if err != nil {
		t.Fatal(err)
	}
	back := notHome(t, laptop, p, line)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if resp, err := p.do(ctx, "GET", "/api/ls?path=", nil, nil, 0); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}
	if p.link() != linkRelay {
		t.Fatal(p.link())
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", "/api/app/events", nil)
	go laptop.s.events(&streamRecorder{h: http.Header{}}, req)
	time.Sleep(2 * time.Second) // it was tried and nobody answered
	back()
	for began := time.Now(); p.link() != linkHome; time.Sleep(50 * time.Millisecond) {
		if time.Since(began) > 15*time.Second {
			t.Fatal("still ", p.link())
		}
	}
	cancel()
	if err := soon(func() error {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.screens != 0 {
			return context.DeadlineExceeded
		}
		return nil
	}); err != nil {
		t.Fatal("a closed screen still counts")
	}
}

type streamRecorder struct{ h http.Header }

func (w *streamRecorder) Header() http.Header         { return w.h }
func (w *streamRecorder) Write(b []byte) (int, error) { return len(b), nil }
func (w *streamRecorder) WriteHeader(int)             {}
func (w *streamRecorder) Flush()                      {}

func TestFindAFasterConnection(t *testing.T) {
	pc, laptop, line := twoDevices(t, 0)
	p, err := laptop.n.a.acct.peer(pc.id())
	if err != nil {
		t.Fatal(err)
	}
	at := "/api/app/devices/" + pc.id() + "/way"
	ask := func(link, text string, changed bool) {
		t.Helper()
		var f wayFound
		began := time.Now()
		laptop.do("POST", at, nil, 200, &f)
		if f.Link != link || f.Text != text || f.Changed != changed || time.Since(began) > checkLimit {
			t.Fatalf("%+v after %s", f, time.Since(began))
		}
		if got := linkTo(laptop, pc.id()); got != link {
			t.Fatal("the screen says ", got)
		}
	}
	back := notHome(t, laptop, p, line)
	p.afresh()
	laptop.do("POST", at, nil, 200, nil)
	ask("relay", "The connection through "+laptop.serverName()+" is the only connection that works right now.", false)
	back()
	ask("home", "Now connected over your home network.", true)
	ask("home", "Already connected over your home network.", false)
	for i := 4; i < 10; i++ {
		laptop.do("POST", at, nil, 200, nil)
	}
	laptop.do("POST", at, nil, 429, nil)
	laptop.do("POST", "/api/app/devices/nobody/way", nil, 404, nil)
}

func (d *device) serverName() string {
	c := d.n.a.acct
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.serverStateLocked()["address"].(string)
}

func TestWordsOfAWay(t *testing.T) {
	for _, c := range []struct {
		f          wayFound
		from, want string
	}{
		{wayFound{Link: linkHome, Changed: true}, "", "Now connected over your home network."},
		{wayFound{Link: linkRelay, Changed: true}, "", "Now connected through Cloudflare."},
		{wayFound{Link: linkTailscale}, "", "Tailscale is the fastest connection right now."},
		{wayFound{Link: linkVPN, Only: true}, "", "Your VPN is the only connection that works right now."},
		{wayFound{Link: linkTailscale, Unsure: true}, "", "Not every connection could be tried just now. Try again in a moment."},
		{wayFound{}, "", "Study PC isn\u2019t answering right now."},
		{wayFound{Link: linkHome, Changed: true}, "Attic NAS", "Attic NAS now connects to Study PC over your home network."},
		{wayFound{Link: linkHome}, "Attic NAS", "Attic NAS already connects to Study PC over your home network."},
	} {
		if got := c.f.words("Study PC", c.from, "Cloudflare"); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

// Someone else can be looking for so long that nothing gets tried. Then nothing may be said
// about which connection is the fastest.
func TestFindWaySaysWhatItDidNotTry(t *testing.T) {
	pc, laptop, line := twoDevices(t, 0)
	p, err := laptop.n.a.acct.peer(pc.id())
	if err != nil {
		t.Fatal(err)
	}
	back := notHome(t, laptop, p, line)
	at := "/api/app/devices/" + pc.id() + "/way"
	laptop.do("POST", at, nil, 200, nil)
	back()
	if err := soon(func() error {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.looking {
			return context.DeadlineExceeded
		}
		p.looking = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var f wayFound
	laptop.do("POST", at, nil, 200, &f)
	if f.Text != "Not every connection could be tried just now. Try again in a moment." || f.Changed || f.Only {
		t.Fatalf("%+v", f)
	}
}

// A transfer that is under way is left alone, though the device takes no new connection at
// this moment.
func TestFindWayLeavesATransferAlone(t *testing.T) {
	pc, laptop, line := twoDevices(t, 0)
	pc.write("Docs/film.mov", strings.Repeat("0123456789abcdef", 8<<20/16))
	p, err := laptop.n.a.acct.peer(pc.id())
	if err != nil {
		t.Fatal(err)
	}
	var resp *peerResp
	if err := soon(func() error {
		r, err := p.do(context.Background(), "GET", "/api/raw?path=Docs/film.mov", nil, nil, 0)
		if err == nil && r.Status != 200 {
			r.Body.Close()
			err = errPeerOffline
		}
		resp = r
		return err
	}); err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if p.link() != linkHome {
		t.Fatal(p.link())
	}
	read := make(chan error, 1)
	n := 0
	go func() {
		b := make([]byte, 64<<10)
		for {
			m, err := resp.Body.Read(b)
			if n += m; err != nil {
				read <- err
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	}()
	_ = line.ln.Close() // what is connected stays
	laptop.do("POST", "/api/app/devices/"+pc.id()+"/way", nil, 200, nil)
	if err := <-read; err != io.EOF || n != 8<<20 {
		t.Fatalf("it broke off after %d bytes: %v", n, err)
	}
}
