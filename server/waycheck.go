package main

// Looking for the way while a screen shows it, and when someone asks for it. A network that
// comes makes every way be looked for (ways.go). But the home network can begin to work with
// nothing to tell of it: another device's firewall lets Netspline through, or macOS is
// allowed to use the local network.

import (
	"cmp"
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"time"

	"netspline/internal/product"
)

const (
	homeSoon   = 5 * time.Second  // how often the home network is tried in the first minute
	homeEvery  = 20 * time.Second // and later
	findAgain  = 10 * time.Second // no way was found: how soon to look again
	checkLimit = 8 * time.Second  // someone waits for the answer
)

// news: something about the device or the networks changed, so it is looked for now, and
// often for a while.
func (p *peer) news() {
	p.mu.Lock()
	p.stirred, p.homed, p.peeked = time.Now(), time.Time{}, time.Time{}
	p.mu.Unlock()
}

// homes are the addresses that can be the home network's.
func homes(addrs []string) []string {
	return slices.DeleteFunc(slices.Clone(addrs), func(a string) bool {
		u, err := url.Parse(a)
		if err != nil {
			return true
		}
		ip, _ := netip.ParseAddr(u.Hostname())
		return inTailnet(ip)
	})
}

// tryHome takes the home network as soon as the device answers there. It only connects, so
// it can be done far more often than comparing the other ways. One that is in use is left
// when the device no longer answers there.
func (p *peer) tryHome() {
	p.mu.Lock()
	defer p.mu.Unlock()
	rt, every := p.route, homeEvery
	if time.Since(p.stirred) < time.Minute {
		every = homeSoon
	}
	if rt == nil || p.homing || p.dead || time.Since(p.homed) < every {
		return
	}
	p.homing, p.homed = true, time.Now()
	go func() {
		pr, _, _ := p.heard()
		if rt.kind == linkHome {
			ctx := context.Background()
			if !rt.active() && !p.answers(ctx, rt) && !p.answers(ctx, rt) { // guard sees to one that is active
				p.cut(rt)
				p.news()
				poke(p.c.look)
			}
		} else if a, ok := knock(context.Background(), homes(pr.LAN), pr.Pins); ok && a.kind == linkHome {
			p.change(rt, newRoute(a.kind, a.addr, a.base, directClient(pr.Pins)))
		}
		p.mu.Lock()
		p.homing = false
		p.mu.Unlock()
	}()
}

// watchWays keeps what the screens show current, for as long as there is one. A screen
// itself only hears of changes.
func (c *acct) watchWays(ctx context.Context) {
	t := time.NewTicker(homeSoon)
	defer t.Stop()
	for {
		c.mu.Lock()
		open := c.screens > 0
		c.mu.Unlock()
		if open {
			c.glance()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.look:
		}
	}
}

// screen counts one that is open, until the function it returns is called.
func (c *acct) screen() (closed func()) {
	c.mu.Lock()
	c.screens++
	first := c.screens == 1
	ps := make([]*peer, 0, len(c.peers))
	for _, p := range c.peers {
		ps = append(ps, p)
	}
	c.mu.Unlock()
	if first {
		for _, p := range ps {
			p.news()
		}
	}
	poke(c.look)
	return func() {
		c.mu.Lock()
		c.screens--
		c.mu.Unlock()
	}
}

// wayFound is what someone who asked for a faster connection is told.
type wayFound struct {
	Link       string `json:"link"` // "": it doesn't answer
	Cloudflare bool   `json:"cloudflare,omitempty"`
	Changed    bool   `json:"changed"`
	Only       bool   `json:"only,omitempty"`   // no other way works
	Unsure     bool   `json:"unsure,omitempty"` // there was no time to try them all
	Text       string `json:"text"`
}

// checkWay tries every way to the device now and takes the best. Who asks while it is being
// done gets the same answer.
func (p *peer) checkWay(ctx context.Context) (wayFound, error) {
	p.mu.Lock()
	run := p.checking
	if run == nil {
		run = &wayCheck{done: make(chan struct{})}
		p.checking = run
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), checkLimit)
			defer cancel()
			run.found = p.check(ctx)
			p.mu.Lock()
			p.checking = nil
			p.mu.Unlock()
			close(run.done)
		}()
	}
	p.mu.Unlock()
	select {
	case <-run.done:
		return run.found, nil
	case <-ctx.Done():
		return wayFound{}, ctx.Err()
	}
}

type wayCheck struct {
	done  chan struct{}
	found wayFound
}

func (p *peer) check(ctx context.Context) wayFound {
	was := p.link()
	if _, online, up := p.heard(); !up || !online {
		p.c.hurry()
	}
	for { // whoever looks already does so with what was known before
		p.mu.Lock()
		if !p.looking {
			p.looking = true
			if p.trial == nil && (p.route == nil || !p.route.active()) {
				p.measures = nil // it says how things were
			}
			break
		}
		p.mu.Unlock()
		if !sleep(ctx, 50*time.Millisecond) {
			return wayFound{Link: was, Unsure: true}
		}
	}
	rt := p.route
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.looking, p.since = false, time.Now()
		p.mu.Unlock()
	}()
	if rt != nil && (!p.lists(rt) || !p.holds(ctx, rt)) {
		p.cut(rt)
		rt = nil
	}
	if rt == nil {
		if to, err := p.find(ctx); err == nil && p.change(nil, to) {
			rt = to
		}
	}
	only := false
	if rt != nil && rt.kind != linkHome {
		var to *peerRoute
		if to, only = p.weigh(ctx, rt); to != nil {
			p.change(rt, to)
		}
	}
	out := wayFound{Link: p.link()}
	out.Changed = out.Link != was
	out.Unsure = ctx.Err() != nil && !out.Changed && out.Link != linkHome
	out.Only = only && !out.Changed && !out.Unsure
	if out.Link == linkRelay {
		p.c.mu.Lock()
		d := p.c.devices[p.id]
		out.Cloudflare = p.c.me2.Cloudflare || d != nil && d.Cloudflare
		p.c.mu.Unlock()
	}
	return out
}

// holds: rt still answers, or carries something. What is under way on it breaks off when it
// is given up, so one refused connection isn't enough for that.
func (p *peer) holds(ctx context.Context, rt *peerRoute) bool {
	was := rt.moved.Load()
	if p.answers(ctx, rt) {
		return true
	}
	if !rt.active() {
		return false
	}
	return sleep(ctx, time.Second) && rt.moved.Load() != was || p.answers(ctx, rt)
}

// active: requests are under way on it.
func (r *peerRoute) active() bool { busy, _ := r.load(); return busy > 0 }

// words says it to the person. from is the server that looked, when it isn't the device in
// front of them, and server the one everything else goes through.
func (f wayFound) words(name, from, server string) string {
	via := map[string]string{linkHome: "over your home network", linkTailscale: "over Tailscale", linkVPN: "over your VPN", linkDirect: "directly over the internet", linkRelay: "through " + server}[f.Link]
	way := map[string]string{linkHome: "Your home network", linkTailscale: "Tailscale", linkVPN: "Your VPN", linkDirect: "A direct connection over the internet", linkRelay: "The connection through " + server}[f.Link]
	switch {
	case f.Unsure:
		return "Not every connection could be tried just now. Try again in a moment."
	case f.Link == "":
		return name + " isn\u2019t answering right now."
	case from != "" && f.Changed:
		return from + " now connects to " + name + " " + via + "."
	case f.Changed:
		return "Now connected " + via + "."
	case f.Link == linkHome && from != "":
		return from + " already connects to " + name + " " + via + "."
	case f.Link == linkHome:
		return "Already connected " + via + "."
	case f.Only:
		return way + " is the only connection that works right now."
	}
	return way + " is the fastest connection right now."
}

// findWay answers "Find a faster connection".
func (s *appServer) findWay(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := s.c.peer(id)
	if err != nil {
		s.reply(w, err)
		return
	}
	key := "way:" + id
	if u := userOf(r); u != nil {
		key += ":" + u.Name
	}
	if !s.a.limiter.take(key, 10, time.Minute) {
		httpErr(w, http.StatusTooManyRequests, "That was tried many times just now. Try again in a minute.")
		return
	}
	f, err := p.checkWay(r.Context())
	if err != nil {
		return // nobody waits any more
	}
	s.c.mu.Lock()
	name, own, server := "", s.c.s.Name, product.Name+" Connect"
	if st := s.c.serverStateLocked(); st["own"] == true {
		server, _ = st["address"].(string)
	}
	if d := s.c.devices[id]; d != nil {
		name = d.P.Name
	}
	s.c.mu.Unlock()
	if f.Cloudflare {
		server = "Cloudflare"
	}
	if s.host != "" { // the program on the person's own computer
		own = ""
	}
	f.Text = f.words(cmp.Or(name, "That device"), own, server)
	writeJSON(w, f)
}
