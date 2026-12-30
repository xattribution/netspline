package main

// The drive on a Mac with the app: a location in Finder's sidebar that the system fills with
// copies it keeps itself (Apple's File Provider). The app adds and removes the location, an
// extension in the app answers the system, and this end has the files: internal/drive/replica
// behind an address on loopback that only the app is told, over its own pipe.

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"netspline/internal/drive"
	"netspline/internal/drive/replica"
	"netspline/internal/setting"
)

type driveFiles struct {
	a     *App
	dir   string
	shell *shellLink
	old   *driveMount   // the drive the plain program has, where the location can't be used
	rest  drive.Mounter // sends what that one left

	op    sync.Mutex // one change at a time
	mu    sync.Mutex
	store *replica.Store
	srv   *http.Server
	path  string
	err   string
	stop  context.CancelFunc
}

func newDriveFiles(a *App, state string, old *driveMount, shell *shellLink) *driveFiles {
	return &driveFiles{a: a, dir: filepath.Join(state, "files"), shell: shell, old: old, rest: drive.NewSender()}
}

func (d *driveFiles) Status() driveStatus {
	d.mu.Lock()
	on := d.store != nil
	s := driveStatus{Available: true, On: on, Path: d.path, Error: d.err, Kind: "files"}
	d.mu.Unlock()
	if o := d.old.Status(); o.On {
		o.Error = s.Error // why it is this one
		return o
	}
	for _, x := range d.Outbox() {
		if x.State == "failed" {
			s.Failed++
		} else {
			s.Pending++
		}
	}
	return s
}

// located is what the app answers about the location.
type located struct {
	path   string // where it is, or where changes went that weren't sent
	left   string // where the changes went of one that had to be taken away first
	unable bool   // this Mac or this copy of the app can't have one
	why    string
}

func (d *driveFiles) ask(extra map[string]any) (located, error) {
	// the system may ask for the top of it before the app hears that it is there
	v, err := d.shell.askFor(90*time.Second, "location", extra)
	m, _ := v.(map[string]any)
	l := located{}
	l.path, _ = m["path"].(string)
	l.left, _ = m["left"].(string)
	l.why, _ = m["why"].(string)
	l.unable, _ = m["unable"].(bool)
	return l, err
}

func (d *driveFiles) Set(on bool) error {
	d.op.Lock()
	defer d.op.Unlock()
	if on {
		return d.on()
	}
	return d.off()
}

func (d *driveFiles) on() error {
	d.mu.Lock()
	is := d.store != nil
	d.mu.Unlock()
	if is || d.old.Status().On {
		return nil
	}
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		return err
	}
	d.a.acct.mu.Lock()
	name := d.a.acct.s.Name
	d.a.acct.mu.Unlock()
	st, err := replica.Open(finderFS{driveFS{d.a.acct}}, replica.Options{
		File: filepath.Join(d.dir, "files.db"), Spool: filepath.Join(d.dir, "sending"), DeviceName: name, Log: log.Printf, Trace: setting.Get("NETSPLINE_DRIVE_TRACE") != "",
		Waits:   d.a.acct.changed,
		Changed: func() { d.shell.say(map[string]any{"tell": "location", "what": "changed"}) },
		Back:    func(string) { d.shell.say(map[string]any{"tell": "location", "what": "back"}) },
	})
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		st.Close()
		return err
	}
	cert, pin, err := ownCert()
	if err != nil {
		st.Close()
		ln.Close()
		return err
	}
	secret := randToken(32)
	srv := &http.Server{Handler: st.Handler(ln.Addr().String(), secret), ReadHeaderTimeout: 15 * time.Second, MaxHeaderBytes: 64 << 10, ErrorLog: quietLog,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13, NextProtos: []string{"http/1.1"}}, TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){}}
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	l, err := d.ask(map[string]any{"on": true, "url": "https://" + ln.Addr().String() + "/", "secret": secret, "pin": pin, "list": st.ID()})
	if err == nil && l.unable {
		_ = srv.Close()
		st.Close()
		if err := d.old.Set(true); err != nil {
			return err
		}
		d.mu.Lock()
		d.err = "Netspline can't stand under Locations on this Mac, so the drive is a folder. " + l.why
		if l.left != "" {
			d.err += " " + unsentIn(l.left)
		}
		d.mu.Unlock()
		return nil
	}
	if err != nil {
		_ = srv.Close()
		st.Close()
		d.mu.Lock()
		d.err = sentence(err)
		d.mu.Unlock()
		return err
	}
	ctx, stop := context.WithCancel(context.Background())
	d.mu.Lock()
	d.store, d.srv, d.path, d.err, d.stop = st, srv, l.path, "", stop
	if l.left != "" { // its list is lost, so nobody can say which of them their devices have
		d.err = "Netspline had to make the drive again. " + unsentIn(l.left)
	}
	d.mu.Unlock()
	go d.moveOver(ctx)
	go d.watch(ctx)
	return nil
}

// ownCert is a certificate for one run. The extension knows it by its hash, from the app: after
// a crash, someone else on this Mac could sit on the port and get to see files and the secret.
func ownCert() (c tls.Certificate, pin string, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return c, "", err
	}
	t := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(1, 0, 0), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return c, "", err
	}
	h := sha256.Sum256(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, hex.EncodeToString(h[:]), nil
}

func unsentIn(dir string) string {
	return fmt.Sprintf("Some changes hadn't been sent. They are in %s", dir)
}

func (d *driveFiles) off() error {
	if d.old.Status().On {
		err := d.old.Set(false)
		d.mu.Lock()
		d.err = d.old.Status().Error
		d.mu.Unlock()
		return err
	}
	d.mu.Lock()
	is := d.store != nil
	d.mu.Unlock()
	if !is { // one can be there all the same: it didn't come back when Netspline started
		return d.sweep()
	}
	l, err := d.ask(map[string]any{"on": false})
	if err != nil {
		d.mu.Lock()
		d.err = sentence(err)
		d.mu.Unlock()
		return err
	}
	d.mu.Lock()
	st := d.store
	d.mu.Unlock()
	if l.path != "" && !st.Sort(l.path) {
		l.path = ""
	}
	d.end()
	_ = os.RemoveAll(d.dir) // the next location starts from nothing
	d.mu.Lock()
	d.path, d.err = "", ""
	if l.path != "" {
		d.err = unsentIn(l.path)
	} else if es, _ := filepath.Glob(filepath.Join(d.old.dir, "outbox", "*.data")); len(es) > 0 {
		d.err = "Some changes from the earlier drive couldn't be sent. They are kept, and sent when the drive is on again"
	}
	d.mu.Unlock()
	return nil
}

// clear removes a location that an earlier run left although nobody wants it any more: the
// device was signed out or removed while the app wasn't there to do it.
func (d *driveFiles) clear() {
	d.op.Lock()
	defer d.op.Unlock()
	if p := d.a.acct.phaseNow(); p != phaseWelcome && p != phaseRemoved && p != phaseReady {
		return // on its way back
	}
	_ = d.sweep()
}

func (d *driveFiles) sweep() error {
	if _, err := os.Stat(d.dir); err != nil {
		return nil
	}
	l, err := d.ask(map[string]any{"on": false})
	if err != nil {
		log.Printf("drive: the location in Finder couldn't be removed: %v", err)
		return err
	}
	if l.path != "" {
		if st, err := replica.Open(nowhereFS{}, replica.Options{File: filepath.Join(d.dir, "files.db"), Spool: filepath.Join(d.dir, "sending")}); err == nil {
			if !st.Sort(l.path) {
				l.path = ""
			}
			st.Close()
		}
	}
	_ = os.RemoveAll(d.dir)
	d.mu.Lock()
	d.err = ""
	if l.path != "" {
		d.err = unsentIn(l.path)
	}
	d.mu.Unlock()
	d.a.acct.changed()
	return nil
}

// finderFS is the same files for a list that is quick to look at every folder again.
type finderFS struct{ driveFS }

func (f finderFS) Changes(ctx context.Context) <-chan string { return f.changes(ctx, changesEvery) }

// nowhereFS is for a store that is only read.
type nowhereFS struct{ drive.FS }

func (nowhereFS) Changes(context.Context) <-chan string { return nil }

func (c *acct) phaseNow() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.phase
}

func (d *driveFiles) end() {
	d.mu.Lock()
	st, srv, stop := d.store, d.srv, d.stop
	d.store, d.srv, d.stop = nil, nil, nil
	d.mu.Unlock()
	if st == nil {
		return
	}
	stop()
	_ = srv.Close()
	st.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = d.rest.Close(ctx)
}

// Stop is for when Netspline ends. The location stays, and what is on this Mac still opens;
// the app has told the system that the rest has to wait.
func (d *driveFiles) Stop() {
	d.op.Lock()
	defer d.op.Unlock()
	d.old.Stop()
	d.end()
}

var madeEvery = 10 * time.Second // shorter in tests

// watch takes the location away when another device removed this one from the account, and
// asks again now and then for what a full disk stopped.
func (d *driveFiles) watch(ctx context.Context) {
	ch := make(chan struct{}, 1)
	c := d.a.acct
	c.mu.Lock()
	c.subs[ch] = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.subs, ch)
		c.mu.Unlock()
	}()
	full := time.NewTicker(10 * time.Minute)
	defer full.Stop()
	made := time.NewTicker(madeEvery)
	defer made.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			if c.phaseNow() == phaseRemoved {
				go func() { _ = d.Set(false); c.changed() }()
				return
			}
		case <-made.C:
			d.mu.Lock()
			st, at := d.store, d.path
			d.mu.Unlock()
			if st != nil {
				st.StillMade(func(p string) bool {
					_, err := os.Lstat(filepath.Join(at, filepath.FromSlash(p)))
					return !errors.Is(err, os.ErrNotExist)
				})
			}
		case <-full.C:
			d.shell.say(map[string]any{"tell": "location", "what": "space"})
		}
	}
}

// moveOver sends what the drive that was a folder left in its outbox, and then forgets that
// drive. What can't be sent stays where it is, and in the list of changes in the settings.
func (d *driveFiles) moveOver(ctx context.Context) {
	dir := d.old.dir
	if _, err := os.Stat(dir); err != nil {
		return
	}
	_ = os.RemoveAll(filepath.Join(dir, "blocks")) // copies of what was opened
	d.a.acct.mu.Lock()
	name := d.a.acct.s.Name
	d.a.acct.mu.Unlock()
	if _, err := d.rest.Mount(ctx, driveFS{d.a.acct}, drive.Options{Dir: dir, DeviceName: name, Log: log.Printf}); err != nil {
		log.Printf("drive: what waits to be sent can't be read: %v", err)
		return
	}
	for {
		if len(d.rest.Outbox()) == 0 {
			if err := d.rest.Unmount(ctx); err == nil && ctx.Err() == nil && d.rest.Status().Pending+d.rest.Status().Failed == 0 {
				_ = os.RemoveAll(dir)
			}
			d.a.acct.changed()
			return
		}
		if !sleep(ctx, 5*time.Second) {
			return
		}
	}
}

func (d *driveFiles) Outbox() []drive.Outgoing {
	if d.old.Status().On {
		return d.old.Outbox()
	}
	out := d.rest.Outbox()
	d.mu.Lock()
	st := d.store
	d.mu.Unlock()
	if st != nil {
		out = append(out, st.Outgoing()...)
	}
	return out
}

// waiting takes what the system says waits to be sent.
func (d *driveFiles) waiting(all []byte) {
	d.mu.Lock()
	st := d.store
	d.mu.Unlock()
	if st != nil {
		st.SetWaiting(all)
		d.a.acct.changed()
	}
}

func (d *driveFiles) Settle(id, action, dir string) error {
	if d.old.Status().On {
		return d.old.Settle(id, action, dir)
	}
	for _, o := range d.rest.Outbox() {
		if o.ID == id {
			return (&driveMount{m: d.rest}).Settle(id, action, dir)
		}
	}
	if action != "retry" {
		return errors.New("that change is in Finder: move or delete the file there")
	}
	d.shell.say(map[string]any{"tell": "location", "what": "again"})
	return nil
}
