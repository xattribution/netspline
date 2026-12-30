package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"netspline/internal/broker/brokertest"
	"netspline/internal/drive"
	"netspline/internal/drive/replica"
)

// macApp plays the app's part: it adds and removes the location, and the extension's calls.
type macApp struct {
	*testing.T
	link        *shellLink
	mu          sync.Mutex
	url, secret string
	pin         string
	on          bool
	told        map[string]int
	answer      map[string]any
	fails, left string
}

func newMacApp(t *testing.T) *macApp {
	m := &macApp{T: t, told: map[string]int{}, answer: map[string]any{"path": t.TempDir()}}
	m.link = &shellLink{wait: map[int]chan shellAnswer{}}
	m.link.say = func(v any) {
		x := v.(map[string]any)
		m.mu.Lock()
		defer m.mu.Unlock()
		if w, ok := x["what"].(string); ok {
			m.told[w]++
			return
		}
		a := shellAnswer{ID: x["id"].(int), Value: m.answer, Error: m.fails}
		if m.on = x["on"].(bool); m.on {
			m.url, m.secret, m.pin = x["url"].(string), x["secret"].(string), x["pin"].(string)
		} else {
			a.Value = map[string]any{"path": m.left}
		}
		go m.link.answer(a)
	}
	return m
}

func (m *macApp) call(method, path string, in, out any) string {
	m.Helper()
	var r io.Reader
	switch b := in.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		r = bytes.NewReader(j)
	}
	q, _ := http.NewRequest(method, m.url+path, r)
	q.Header.Set("Authorization", "Bearer "+m.secret)
	c := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
		if h := sha256.Sum256(raw[0]); hex.EncodeToString(h[:]) != m.pin {
			return errors.New("someone else answers")
		}
		return nil
	}}}}
	a, err := c.Do(q)
	if err != nil {
		m.Fatal(err)
	}
	defer a.Body.Close()
	b, _ := io.ReadAll(a.Body)
	ls := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	if out != nil {
		if err := json.Unmarshal(ls[len(ls)-1], out); err != nil {
			m.Fatalf("%s: %v in %s", path, err, b)
		}
	}
	return string(b)
}

func (m *macApp) at(p string) (i replica.Item) {
	m.Helper()
	id := replica.Root
	for _, n := range strings.Split(p, "/") {
		var l struct{ Items []replica.Item }
		said := m.call("GET", "children?id="+id, nil, &l)
		found := false
		for _, x := range l.Items {
			if x.Name == n {
				i, id, found = x, x.ID, true
			}
		}
		if !found {
			m.Fatalf("%s: no %s in %s", p, n, said)
		}
	}
	return i
}

func TestFilesInFinder(t *testing.T) {
	was := changesEvery
	changesEvery = 300 * time.Millisecond
	defer func() { changesEvery = was }()
	defer func(was time.Duration) { madeEvery = was }(madeEvery)
	madeEvery = 2 * time.Second
	srv := brokertest.NewTest(t)
	const who = "ann@example.test"
	pc := newDevice(t, srv, "Study PC", "linux", true)
	pc.write("Docs/a.txt", "hello")
	pc.write("Docs/Sub/b.txt", "b")
	pc.signIn(srv, who)
	pc.ready()
	mac := newDevice(t, srv, "Laptop", "mac", true)
	mac.approveOn(srv, pc, who)
	pc.do("POST", "/api/app/folders", map[string]string{"path": filepath.Join(pc.dir, "Docs")}, 200, nil)

	// the drive this Mac had before left a change that nobody has
	state := t.TempDir()
	left := drive.NewSender()
	if _, err := left.Mount(context.Background(), nobodyFS{}, drive.Options{Dir: filepath.Join(state, "drive")}); err != nil {
		t.Fatal(err)
	}
	if err := left.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	box := filepath.Join(state, "drive", "outbox")
	for f, c := range map[string]string{"1-a.data": "from before", "1-a.json": `{"id":"1-a","path":"Study PC/Docs/before.txt","size":11,"mtime":1700000000123,"state":"queued","since":1}`} {
		if err := os.WriteFile(filepath.Join(box, f), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	app := newMacApp(t)
	d := newDriveFiles(mac.n.a, state, &driveMount{a: mac.n.a, dir: filepath.Join(state, "drive"), m: drive.NewSender()}, app.link)
	mac.s.drive, mac.s.shell = d, app.link
	defer d.Stop()
	mac.do("POST", "/api/app/drive", map[string]bool{"on": true}, 200, nil)
	if s := d.Status(); !s.On || s.Kind != "files" || s.Path == "" || !app.on {
		t.Fatalf("%+v", s)
	}
	docs, a := app.at("Study PC/Docs"), app.at("Study PC/Docs/a.txt")
	if app.call("GET", "content?id="+a.ID, nil, nil) != "hello" {
		t.Error("the content is different")
	}
	if !app.at("Study PC").Fixed || !docs.Fixed || docs.ReadOnly {
		t.Errorf("%+v", docs)
	}
	disk := func(p string) string { b, _ := os.ReadFile(filepath.Join(pc.dir, "Docs", p)); return string(b) }
	if err := soon(func() error {
		if disk("before.txt") != "from before" {
			return errors.New("the change from before wasn't sent")
		}
		if _, err := os.Stat(filepath.Join(state, "drive")); err == nil {
			return errors.New("the old drive's folder stays")
		}
		return nil
	}); err != nil {
		t.Error(err)
	}

	var took struct{ Content int64 }
	app.call("POST", "take", "new", &took)
	var out struct {
		Item  replica.Item
		Other bool
		Error string
	}
	app.call("POST", "create", map[string]any{"parent": docs.ID, "name": "n.txt", "content": took.Content, "mtime": 1700000000123}, &out)
	if out.Item.Name != "n.txt" || disk("n.txt") != "new" {
		t.Errorf("%+v", out)
	}

	// started without a connection, nobody has said yet what the devices are called
	c := mac.n.a.acct
	c.mu.Lock()
	was2 := c.devices
	c.devices = map[string]*acctDevice{}
	c.mu.Unlock()
	names := driveFS{c}.deviceDirs()
	c.mu.Lock()
	c.devices = was2
	c.mu.Unlock()
	if names["Study PC"] != pc.id() {
		t.Errorf("the folder of the device is called something else: %v", names)
	}

	// a name the PC won't have: it says so once, and the system doesn't try it forever
	app.call("POST", "take", "odd", &took)
	var no struct{ Error, Code string }
	app.call("POST", "create", map[string]any{"parent": docs.ID, "name": "new\nline.txt", "content": took.Content, "mtime": 1700000000123}, &no)
	if no.Code != "refused" || no.Error != "“Study PC” can’t store something with this name." {
		t.Errorf("%+v", no)
	}
	// The system lists only changes to what we know, so what is new and can't be stored is listed
	// by us, until it is stored or isn't on this Mac any more. Without that nobody is warned.
	app.call("POST", "take", "odd", &took)
	app.call("POST", "create", map[string]any{"parent": docs.ID, "name": "out\\side.txt", "content": took.Content, "mtime": 1700000000123}, nil)
	d.store.StillMade(func(p string) bool { return p == "Study PC/Docs/out\\side.txt" }) // the other one isn't
	if o := d.Outbox(); len(o) != 1 || o[0].State != "failed" || o[0].Error != no.Error || o[0].Size != 3 || o[0].Path != "Study PC/Docs/out\\side.txt" {
		t.Errorf("%+v", o)
	}
	if err := soon(func() error {
		if n := d.Status().Failed; n > 0 {
			return errors.New("it is listed although it isn't there any more")
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
	app.call("POST", "create", map[string]any{"parent": docs.ID, "name": "in\\out", "dir": true}, &no)
	if no.Code != "refused" {
		t.Errorf("a folder: %+v", no)
	}

	// moved on the PC: here it is the same file
	time.Sleep(4 * changesEvery)
	if err := os.Rename(filepath.Join(pc.dir, "Docs/a.txt"), filepath.Join(pc.dir, "Docs/Sub/z.txt")); err != nil {
		t.Fatal(err)
	}
	app.at("Study PC/Docs/Sub/b.txt") // the system looks into the folder
	var i replica.Item
	if err := soon(func() error {
		i = replica.Item{}
		app.call("GET", "item?id="+a.ID, nil, &i)
		if runtime.GOOS == "windows" { // gives no number that stays with a file, so it is a new one
			var l struct{ Items []replica.Item }
			app.call("GET", "children?id="+app.at("Study PC/Docs/Sub").ID, nil, &l)
			for _, i = range l.Items {
				if i.Name == "z.txt" && i.ID != a.ID && app.call("GET", "content?id="+i.ID, nil, nil) == "hello" {
					return nil
				}
			}
			return errors.New("it isn't there under its new name")
		}
		if i.Name != "z.txt" {
			return errors.New("it isn't known under its new name")
		}
		return nil
	}); err != nil {
		t.Error(err, i)
	}
	if app.told["changed"] == 0 {
		t.Error("the system wasn't told to ask")
	}

	// off, by hand, with something that wasn't sent; and a Mac that can't have a location gets the drive as a folder
	app.left = filepath.Join(t.TempDir(), "Netspline (date)")
	_ = os.MkdirAll(filepath.Join(app.left, "Study PC/Docs"), 0o755)
	_ = os.WriteFile(filepath.Join(app.left, "Study PC/Docs/unsent.txt"), []byte("mine"), 0o644)
	mac.do("POST", "/api/app/drive", map[string]bool{"on": false}, 200, nil)
	if s := d.Status(); s.On || app.on || !strings.HasSuffix(s.Error, app.left) {
		t.Errorf("%+v", s)
	}
	if _, err := os.Stat(filepath.Join(state, "files")); err == nil {
		t.Error("the list of files stays")
	}
	app.left = ""
	app.answer = map[string]any{"unable": true, "why": "Move Netspline to Applications."}
	mac.do("POST", "/api/app/drive", map[string]bool{"on": true}, 200, nil)
	if s := d.Status(); !s.On || s.Kind != "" || !strings.HasSuffix(s.Error, "Move Netspline to Applications.") {
		t.Errorf("%+v", s)
	}
	mac.do("POST", "/api/app/drive", map[string]bool{"on": false}, 200, nil)
	app.answer, app.fails = nil, "The Mac said no"
	mac.do("POST", "/api/app/drive", map[string]bool{"on": true}, 400, nil)
	if s := d.Status(); s.On || s.Error != "The Mac said no" {
		t.Errorf("%+v", s)
	}
	// the location can be there from before, and turning it off takes it away then too
	app.answer, app.fails, app.on = nil, "", true
	mac.do("POST", "/api/app/drive", map[string]bool{"on": false}, 200, nil)
	if s := d.Status(); s.Error != "" || app.on {
		t.Errorf("it stays in Finder: %+v", s)
	}
	// the list of files was lost, and the app had to make the location again
	app.answer = map[string]any{"path": "/x", "left": "/y/Netspline (date)"}
	mac.do("POST", "/api/app/drive", map[string]bool{"on": true}, 200, nil)
	if s := d.Status(); !s.On || !strings.HasSuffix(s.Error, "They are in /y/Netspline (date)") {
		t.Errorf("nobody says where the changes are: %+v", s)
	}
	mac.do("POST", "/api/app/drive", map[string]bool{"on": false}, 200, nil)
	app.answer = map[string]any{"path": "/x"}

	// signing out says where the changes are: the page that said it is gone then
	mac2 := newDevice(t, srv, "Mini", "mac", true)
	mac2.approveOn(srv, pc, who)
	app2 := newMacApp(t)
	d2 := newDriveFiles(mac2.n.a, t.TempDir(), &driveMount{a: mac2.n.a, dir: filepath.Join(t.TempDir(), "drive"), m: drive.NewSender()}, app2.link)
	mac2.s.drive, mac2.s.shell = d2, app2.link
	mac2.do("POST", "/api/app/drive", map[string]bool{"on": true}, 200, nil)
	app2.left = filepath.Join(t.TempDir(), "Netspline (date)")
	_ = os.MkdirAll(app2.left, 0o755)
	_ = os.WriteFile(filepath.Join(app2.left, "unsent.txt"), []byte("mine"), 0o644)
	var out2 struct{ Note string }
	mac2.do("POST", "/api/app/signout", map[string]bool{}, 200, &out2)
	if !strings.HasSuffix(out2.Note, app2.left) {
		t.Errorf("%+v", out2)
	}

	// another device takes this one off the account
	mac.do("POST", "/api/app/drive", map[string]bool{"on": true}, 200, nil)
	pc.do("DELETE", "/api/app/devices/"+mac.id(), nil, 200, nil)
	if err := soon(func() error {
		app.mu.Lock()
		defer app.mu.Unlock()
		if app.on {
			return errors.New("the location stays after the device was removed")
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
	d.Stop()
	if err := soon(func() error { // nobody reads changesEvery any more
		c := mac.n.a.acct
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.subs) > 0 {
			return errors.New("someone still follows the devices")
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
}

type nobodyFS struct{ drive.FS }

func (nobodyFS) Changes(ctx context.Context) <-chan string { return make(chan string) }
func (nobodyFS) List(context.Context, string) ([]drive.Info, error) {
	return nil, drive.ErrOffline
}
func (nobodyFS) Online(string) (bool, time.Time) { return false, time.Time{} }
