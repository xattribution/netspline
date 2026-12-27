//go:build linux

package main

// How soon the home network is found, on the networks of routes_netns_test.go: what a screen
// that is open says after the home network came, the port opened or an address changed.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// boxScreen is an app's window that is open: like the Mac app it reads the state when it is
// told that something changed, and at no other time.
func boxScreen(c *acct, link func(id string) string, say func(string, func(url.Values) (string, error))) {
	var mu sync.Mutex
	var seen []string
	var is string
	say("/screen", func(q url.Values) (string, error) {
		ch := make(chan struct{}, 1)
		c.mu.Lock()
		c.subs[ch] = true
		c.mu.Unlock()
		c.screen()
		began := time.Now()
		look := func() {
			l := link(q.Get("id"))
			mu.Lock()
			defer mu.Unlock()
			if l != is {
				is, seen = l, append(seen, fmt.Sprintf("%s at %.1fs", l, time.Since(began).Seconds()))
			}
		}
		look()
		go func() {
			for range ch {
				look()
			}
		}()
		return "", nil
	})
	say("/find", func(q url.Values) (string, error) {
		p, err := c.peer(q.Get("id"))
		if err != nil {
			return "", err
		}
		f, err := p.checkWay(context.Background())
		b, _ := json.Marshal(f)
		return string(b), err
	})
	say("/shown", func(url.Values) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := json.Marshal(append([]string{is}, seen...))
		return string(b), nil
	})
}

func (w *world) shown() (is string, seen []string) {
	w.t.Helper()
	var l []string
	if err := json.Unmarshal([]byte(w.pc.call("/shown", nil)), &l); err != nil || len(l) == 0 {
		w.t.Fatal(l, err)
	}
	return l[0], l[1:]
}

// says waits until the PC's screen shows the NAS as connected by link.
func (w *world) says(what, link string, within time.Duration) {
	w.t.Helper()
	most := within
	if os.Getenv("NETSPLINE_TEST_NETNS") == "before" { // how it was, for the numbers
		most = 4 * time.Minute
	}
	began := time.Now()
	for {
		is, seen := w.shown()
		if took := time.Since(began); is == link {
			w.t.Logf("%-40s %-9s after %5.1fs", what, link, took.Seconds())
			if took > within {
				w.t.Errorf("%s: only after %.1fs, by %v", what, took.Seconds(), seen)
			}
			return
		} else if took > most {
			w.t.Fatalf("%s: still %q after %.0fs, by %v", what, is, took.Seconds(), seen)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// finds has someone ask for a faster connection, and wants link and an answer in time.
func (w *world) finds(what, link string, changed, only bool) {
	w.t.Helper()
	began := time.Now()
	var f wayFound
	s := w.pc.call("/find", url.Values{"id": {w.nas.id}})
	took := time.Since(began)
	if err := json.Unmarshal([]byte(s), &f); err != nil {
		w.t.Fatal(s, err)
	}
	w.t.Logf("%-40s %-9s after %5.1fs, asked for: %s", what, f.Link, took.Seconds(), s)
	if f.Link != link || f.Changed != changed || f.Only != only || took > checkLimit+time.Second {
		w.t.Errorf("%s: %s after %.1fs, want %s, changed %v, only %v", what, s, took.Seconds(), link, changed, only)
	}
}

func (b *box) exec(args ...string) {
	b.t.Helper()
	sh(b.t, append([]string{"ip", "netns", "exec", b.ns}, args...)...)
}

// shut has b's firewall drop what comes to Netspline over the home network, or not any more.
func (b *box) shut(on bool) {
	b.exec("iptables", map[bool]string{true: "-I", false: "-D"}[on], "INPUT", "-i", "home0", "-p", "tcp", "--dport", "47823", "-j", "DROP")
}

func TestRoutesFound(t *testing.T) {
	const soonest = 20 * time.Second
	for _, c := range []struct {
		name string
		run  func(t *testing.T, w *world, screen func())
	}{
		{"home comes late", func(t *testing.T, w *world, screen func()) {
			w.home(w.pc, false)
			screen()
			w.says("away", "tailscale", soonest)
			time.Sleep(10 * time.Second)
			w.home(w.pc, true)
			w.says("the home network came", "home", 10*time.Second)
		}},
		{"home comes late, no VPN", func(t *testing.T, w *world, screen func()) {
			w.vpn.dead.Store(true)
			w.home(w.pc, false)
			screen()
			w.says("away", "relay", soonest)
			time.Sleep(10 * time.Second)
			w.home(w.pc, true)
			w.says("the home network came", "home", 10*time.Second)
		}},
		{"the port is closed for a while", func(t *testing.T, w *world, screen func()) {
			w.nas.shut(true)
			screen()
			w.says("closed", "tailscale", soonest)
			time.Sleep(10 * time.Second)
			w.nas.shut(false)
			w.says("the port opened", "home", soonest)
		}},
		{"the port is closed for a while, no VPN", func(t *testing.T, w *world, screen func()) {
			w.vpn.dead.Store(true)
			w.nas.shut(true)
			screen()
			w.says("closed", "relay", soonest)
			time.Sleep(10 * time.Second)
			w.nas.shut(false)
			w.says("the port opened", "home", soonest)
		}},
		{"the system forbids the home network", func(t *testing.T, w *world, screen func()) { // as macOS does until it is allowed
			w.pc.ip("route", "add", "prohibit", "192.168.77.2/32")
			screen()
			w.says("forbidden", "tailscale", soonest)
			time.Sleep(10 * time.Second)
			w.pc.ip("route", "del", "prohibit", "192.168.77.2/32")
			w.says("allowed", "home", soonest)
		}},
		{"the NAS gets another address", func(t *testing.T, w *world, screen func()) {
			screen()
			w.says("home", "home", soonest)
			w.nas.ip("addr", "del", "192.168.77.2/24", "dev", "home0")
			w.nas.ip("addr", "add", "192.168.77.22/24", "dev", "home0")
			time.Sleep(time.Second)
			w.says("another address", "home", soonest)
			if err := soon(func() error {
				if l := w.pc.call("/presence", url.Values{"id": {w.nas.id}}); !strings.Contains(l, "192.168.77.22:") || strings.Contains(l, "192.168.77.2:") {
					return fmt.Errorf("%s", l)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			w.nas.call("/make", url.Values{"name": {"a"}, "mb": {"1"}})
			w.move("read", "a", nil).wants(t, "home", 4*time.Second)
		}},
		{"the NAS comes home", func(t *testing.T, w *world, screen func()) {
			w.home(w.nas, false)
			screen()
			w.says("the NAS is away", "tailscale", soonest)
			time.Sleep(10 * time.Second)
			w.home(w.nas, true)
			w.says("the NAS came home", "home", soonest)
		}},
		{"home goes silent", func(t *testing.T, w *world, screen func()) {
			screen()
			w.says("home", "home", soonest)
			w.mute(w.nas, true)
			w.says("nothing gets through at home", "tailscale", 30*time.Second)
			w.mute(w.nas, false)
			w.says("it does again", "home", soonest)
		}},
		{"files are opened all along", func(t *testing.T, w *world, screen func()) {
			w.nas.call("/make", url.Values{"name": {"a"}, "mb": {"1"}})
			w.nas.shut(true)
			screen()
			w.says("closed", "tailscale", soonest)
			w.move("read", "a", nil)
			time.Sleep(8 * time.Second)
			w.nas.shut(false)
			w.says("the port opened", "home", soonest)
		}},
		{"two cards in one network", func(t *testing.T, w *world, screen func()) {
			w.srv.ip("link", "add", "ppc2", "type", "veth", "peer", "name", "home1", "netns", w.pc.ns)
			w.srv.ip("link", "set", "ppc2", "master", "br0", "up")
			w.pc.ip("addr", "add", "192.168.77.33/24", "dev", "home1", "metric", "200")
			w.pc.ip("link", "set", "home1", "up")
			time.Sleep(3 * time.Second)
			screen()
			w.says("both", "home", soonest)
			w.home(w.pc, false)
			w.says("the first one is gone", "home", soonest)
			w.pc.ip("link", "set", "home1", "down")
			w.says("both are gone", "tailscale", 20*time.Second)
			w.pc.ip("link", "set", "home1", "up")
			w.says("the second one came", "home", 10*time.Second)
			w.home(w.pc, true)
			time.Sleep(3 * time.Second)
			w.says("both came", "home", soonest)
		}},
		{"the VPN comes back", func(t *testing.T, w *world, screen func()) { // with nothing to tell of it, and nothing opened on the NAS
			w.home(w.pc, false)
			w.vpn.dead.Store(true)
			time.Sleep(3 * time.Second)
			screen()
			w.says("away", "relay", soonest)
			w.vpn.dead.Store(false)
			w.says("the VPN is back", "tailscale", 70*time.Second)
		}},
		{"asked for", func(t *testing.T, w *world, _ func()) {
			w.nas.shut(true)
			if err := soon(func() error {
				if w.pc.call("/presence", url.Values{"id": {w.nas.id}}) == "" {
					return errors.New("the PC doesn't know the NAS's addresses")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			w.finds("closed", "tailscale", true, false)
			w.finds("still closed", "tailscale", false, false)
			w.nas.shut(false)
			w.finds("the port opened", "home", true, false)
			w.finds("once more", "home", false, false)
			w.mute(w.nas, true)
			w.finds("nothing gets through at home", "tailscale", true, false)
			w.vpn.dead.Store(true)
			w.finds("nor over the VPN", "relay", true, false)
			w.finds("still", "relay", false, true)
			w.vpn.dead.Store(false)
			w.finds("the VPN is back", "tailscale", true, false)
			w.vpn.set(200*time.Millisecond, 100)
			w.finds("it leads around the world", "relay", true, false)
			w.finds("still", "relay", false, false)
			w.mute(w.nas, false)
			w.finds("home again", "home", true, false)
		}},
		{"asleep and moved", func(t *testing.T, w *world, screen func()) {
			w.home(w.pc, false)
			screen()
			w.says("away", "tailscale", soonest)
			w.pc.nap(65*time.Second, func() { w.pc.ip("link", "set", "home0", "up") })
			w.home(w.pc, true) // the system says so once it is awake
			w.says("awake at home", "home", 15*time.Second)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			c.run(t, w, func() { w.pc.call("/screen", url.Values{"id": {w.nas.id}}) })
		})
	}
}
