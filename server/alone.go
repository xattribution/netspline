package main

// A server that has no accounts: NETSPLINE_SERVE_CONNECT isn't set, or that part didn't start,
// or it is a device on someone else's account, which is its owner's business and not that
// of everyone who opens its pages. People get the same app in the browser. It works with
// an acct for each user that is on no account and never on one: the copies that run on
// this server, and the pages that listen for news.

import "context"

// aloneFor is that of the user uid, made when first asked for.
func (a *App) aloneFor(uid int64) *acct {
	a.alone.mu.Lock()
	defer a.alone.mu.Unlock()
	if c := a.alone.byUser[uid]; c != nil {
		return c
	}
	c := &acct{a: a, kind: "nas", uid: uid, alone: true, retired: true} // retired: nothing of it is saved
	c.life, c.end = context.WithCancel(context.Background())
	c.blank()
	c.s.Name = a.nasName()
	if a.acct.on() { // what the devices of that account call it
		a.acct.mu.Lock()
		c.s.Name = a.acct.s.Name
		a.acct.mu.Unlock()
	}
	if a.alone.byUser == nil {
		a.alone.byUser = map[int64]*acct{}
	}
	a.alone.byUser[uid] = c
	c.goOnCopies()
	return c
}

// startAlone goes on with the copies that ran when the server stopped.
func (a *App) startAlone() {
	for _, uid := range a.ids(`SELECT DISTINCT user_id FROM copies WHERE me='' AND user_id IN (SELECT id FROM users WHERE disabled=0)`) {
		a.aloneFor(uid)
	}
}

// endAlone ends what the user uid has open, once they are turned off or deleted.
func (a *App) endAlone(uid int64) {
	if c := a.alone.drop(uid); c != nil {
		c.copies.endAll()
		c.putDown()
	}
}

func (a *App) stopAlone() {
	for _, c := range a.alone.all() {
		c.putDown()
	}
}

// aloneState tells the pages that no other device can sign in here, and an admin why.
func (a *App) aloneState(u *User, host map[string]any) {
	if a.hosted != nil {
		return
	}
	host["alone"], host["tether"] = true, u.Admin && a.st.get("tether") == "1"
	if a.acct.on() {
		host["account_at"] = a.acct.server()
	}
	if a.host != nil && u.Admin {
		host["trouble"] = a.host.err
	}
}
