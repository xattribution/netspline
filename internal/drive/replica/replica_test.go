package replica

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netspline/internal/drive"
	"netspline/internal/drive/localfs"
)

// world is two devices, Attic and Study, with the shared folder Docs each, and a system
// that has been told about them.
type world struct {
	*testing.T
	dir, state string
	fs         *localfs.FS
	plain      bool // the devices don't say what their disks call a file, like Windows
	s          *Store
	anchor     string
	told       atomic.Int64
	back       chan string
}

func newWorld(t *testing.T, files map[string]string) *world {
	w := &world{T: t, dir: t.TempDir(), state: t.TempDir(), back: make(chan string, 9)}
	for _, d := range []string{"Attic/Docs", "Study/Docs"} {
		if err := os.MkdirAll(filepath.Join(w.dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for p, c := range files {
		w.write(p, c)
	}
	f, err := localfs.New(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	w.fs = f
	w.open()
	w.anchor = w.s.Anchor()
	t.Cleanup(func() { w.s.Close(); f.Close() })
	return w
}

func (w *world) open() {
	w.Helper()
	var f drive.FS = w.fs
	if w.plain {
		f = plainFS{w.fs}
	}
	s, err := Open(f, Options{File: filepath.Join(w.state, "files.db"), Spool: filepath.Join(w.state, "spool"), DeviceName: "Laptop",
		Changed: func() { w.told.Add(1) }, Back: func(d string) { w.back <- d }, Log: w.Logf})
	if err != nil {
		w.Fatal(err)
	}
	w.s = s
}

type plainFS struct{ *localfs.FS }

func (f plainFS) List(ctx context.Context, dir string) ([]drive.Info, error) {
	is, err := f.FS.List(ctx, dir)
	for i := range is {
		is[i].ID = ""
	}
	return is, err
}

func (f plainFS) Stat(ctx context.Context, p string) (drive.Info, error) {
	i, err := f.FS.Stat(ctx, p)
	i.ID = ""
	return i, err
}

func (w *world) write(p, c string) {
	w.Helper()
	f := filepath.Join(w.dir, p)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		w.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(c), 0o644); err != nil {
		w.Fatal(err)
	}
}

func (w *world) onDisk(p string) string {
	b, err := os.ReadFile(filepath.Join(w.dir, p))
	if err != nil {
		return "(" + err.Error()[strings.LastIndex(err.Error(), ":")+2:] + ")"
	}
	return string(b)
}

func (w *world) ls(id string) []Item {
	w.Helper()
	var all []Item
	for after := ""; ; {
		is, next, err := w.s.Children(context.Background(), id, after, 0)
		if err != nil {
			w.Fatalf("listing %s: %v", id, err)
		}
		if all = append(all, is...); next == "" {
			return all
		}
		after = next
	}
}

// at finds an item by its path here, opening folders on the way.
func (w *world) at(p string) Item {
	w.Helper()
	id, i := Root, Item{}
	for _, n := range strings.Split(p, "/") {
		is := w.ls(id)
		k := slices.IndexFunc(is, func(i Item) bool { return i.Name == n })
		if k < 0 {
			w.Fatalf("%s: there is no %s, only %v", p, n, names(is))
		}
		i, id = is[k], is[k].ID
	}
	return i
}

func names(is []Item) (out []string) {
	for _, i := range is {
		out = append(out, i.Name)
	}
	slices.Sort(out)
	return out
}

// news is what the system hears next.
func (w *world) news() (items map[string]Item, gone []string) {
	w.Helper()
	items = map[string]Item{}
	for {
		is, g, next, more, err := w.s.Changes(w.anchor, 3)
		if err != nil {
			w.Fatal(err)
		}
		for _, i := range is {
			items[i.ID] = i
		}
		gone, w.anchor = append(gone, g...), next
		if !more {
			return items, gone
		}
	}
}

func (w *world) until(what string, ok func() bool) {
	w.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			w.Fatal("it didn't happen: " + what)
		}
	}
}

func (w *world) take(c string) *Upload {
	w.Helper()
	u, err := w.s.Take(strings.NewReader(c), int64(len(c)))
	if err != nil {
		w.Fatal(err)
	}
	return u
}

func (w *world) read(i Item) string {
	w.Helper()
	var b bytes.Buffer
	if err := w.s.Read(context.Background(), i.ID, i.Version, 0, i.Size, &b); err != nil {
		w.Fatalf("reading %s: %v", i.Name, err)
	}
	return b.String()
}

var ctx = context.Background()

const mtime = 1700000000123

func TestLooking(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "hello", "Study/Docs/Sub/b.txt": "b"})
	if got := names(w.ls(Root)); !slices.Equal(got, []string{"Attic", "Study"}) {
		t.Fatal(got)
	}
	study, docs, a, sub := w.at("Study"), w.at("Study/Docs"), w.at("Study/Docs/a.txt"), w.at("Study/Docs/Sub")
	if !study.Fixed || !study.ReadOnly || !study.Device || !docs.Fixed || docs.ReadOnly || docs.Device || a.Fixed || a.ReadOnly || !sub.Dir {
		t.Errorf("%+v\n%+v\n%+v\n%+v", study, docs, a, sub)
	}
	if a.Parent != docs.ID || a.Size != 5 || a.Version == "" || w.read(a) != "hello" {
		t.Errorf("%+v", a)
	}
	if i, err := w.s.Item(a.ID); err != nil || i != a {
		t.Errorf("%+v %v", i, err)
	}
	if _, err := w.s.Item("99999"); !errors.Is(err, drive.ErrNotExist) {
		t.Error(err)
	}
	if _, _, err := w.s.Children(ctx, a.ID, "", 0); !errors.Is(err, drive.ErrNotDir) {
		t.Error(err)
	}
	w.news()
	w.ls(docs.ID) // nothing is different
	if is, gone := w.news(); len(is)+len(gone) > 0 {
		t.Error("told again", is, gone)
	}
	// the same after a restart
	w.s.Close()
	w.open()
	if i, err := w.s.Item(a.ID); err != nil || i != a {
		t.Errorf("after a restart: %+v %v", i, err)
	}
	if is, gone := w.news(); len(is)+len(gone) > 0 {
		t.Error("told again after a restart", is, gone)
	}
	if _, _, _, _, err := w.s.Changes("x."+strings.Split(w.anchor, ".")[1], 0); !errors.Is(err, ErrExpired) {
		t.Error("an anchor of another list:", err)
	}
}

// Without a number from the disk what was moved is a new file, and the old one is gone.
func TestMovedWithoutNumbers(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "one", "Study/Docs/Sub/b.txt": "b", "Study/Docs/Sub/deep/c.txt": "c"})
	w.s.Close()
	w.plain = true
	w.state = t.TempDir()
	w.open()
	w.anchor = w.s.Anchor()
	a, sub, b, c := w.at("Study/Docs/a.txt"), w.at("Study/Docs/Sub"), w.at("Study/Docs/Sub/b.txt"), w.at("Study/Docs/Sub/deep/c.txt")
	w.news()
	disk := func(p string) string { return filepath.Join(w.dir, "Study/Docs", p) }

	must(t, os.Rename(disk("a.txt"), disk("z.txt")))
	w.fs.Changed("Study/Docs")
	w.until("the old name is gone", func() bool { _, err := w.s.Item(a.ID); return err != nil })
	z := w.at("Study/Docs/z.txt")
	if is, gone := w.news(); !slices.Equal(gone, []string{a.ID}) || is[z.ID].Name != "z.txt" || z.ID == a.ID || w.read(z) != "one" {
		t.Error(is, gone, z)
	}
	must(t, os.Rename(disk("Sub"), disk("New")))
	w.fs.Changed("Study/Docs")
	w.until("the folder is gone", func() bool { _, err := w.s.Item(sub.ID); return err != nil })
	_, gone := w.news()
	for _, i := range []Item{sub, b, c} {
		if !slices.Contains(gone, i.ID) {
			t.Errorf("%s isn't said to be gone", i.Name)
		}
	}
	if got := w.read(w.at("Study/Docs/New/deep/c.txt")); got != "c" {
		t.Error(got)
	}
	must(t, os.Remove(disk("z.txt")))
	must(t, os.Mkdir(disk("z.txt"), 0o755))
	w.fs.Changed("Study/Docs")
	w.until("a folder now", func() bool { _, err := w.s.Item(z.ID); return err != nil })
	if i := w.at("Study/Docs/z.txt"); !i.Dir {
		t.Errorf("%+v", i)
	}
}

func TestChangesElsewhere(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows gives no number that stays with a file: TestMovedWithoutNumbers")
	}
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "one", "Study/Docs/keep.txt": "k", "Study/Docs/Sub/b.txt": "b", "Study/Docs/Old/deep/c.txt": "c", "Study/Docs/Never/x.txt": "x"})
	docs, a, sub, b, old, deep := w.at("Study/Docs"), w.at("Study/Docs/a.txt"), w.at("Study/Docs/Sub"), w.at("Study/Docs/Sub/b.txt"), w.at("Study/Docs/Old"), w.at("Study/Docs/Old/deep")
	c := w.at("Study/Docs/Old/deep/c.txt")
	w.news()
	disk := func(p string) string { return filepath.Join(w.dir, "Study/Docs", p) }

	w.write("Study/Docs/a.txt", "two!")
	w.fs.Changed("Study/Docs")
	w.until("a new version", func() bool { i, _ := w.s.Item(a.ID); return i.Version != a.Version })
	if is, gone := w.news(); len(gone) > 0 || len(is) != 1 || is[a.ID].Size != 4 {
		t.Error(is, gone)
	}

	// renamed, moved to another folder, and a folder moved with all that is in it
	must(t, os.Rename(disk("a.txt"), disk("z.txt")))
	w.fs.Changed("Study/Docs")
	w.until("the new name", func() bool { i, _ := w.s.Item(a.ID); return i.Name == "z.txt" })
	must(t, os.Rename(disk("Sub/b.txt"), disk("b2.txt")))
	w.fs.Changed("Study/Docs/Sub")
	w.fs.Changed("Study/Docs")
	w.until("the new place", func() bool { i, _ := w.s.Item(b.ID); return i.Name == "b2.txt" && i.Parent == docs.ID })
	must(t, os.Rename(disk("Old"), disk("Sub/New")))
	w.fs.Changed("Study/Docs/Old/deep")
	w.fs.Changed("Study/Docs/Old")
	w.fs.Changed("Study/Docs")
	w.fs.Changed("Study/Docs/Sub")
	w.until("the moved folder", func() bool { i, _ := w.s.Item(old.ID); return i.Name == "New" && i.Parent == sub.ID })
	if p, err := w.s.Path(c.ID); p != "Study/Docs/Sub/New/deep/c.txt" || err != nil {
		t.Error(p, err)
	}
	is, gone := w.news()
	if len(gone) > 0 {
		t.Error("said to be gone:", gone)
	}
	for _, i := range []Item{a, b, old} {
		if _, ok := is[i.ID]; !ok {
			t.Errorf("nothing about %s", i.Name)
		}
	}
	// only one of the two folders is said to have changed
	must(t, os.Rename(disk("b2.txt"), disk("Sub/b3.txt")))
	w.fs.Changed("Study/Docs/Sub")
	w.until("found by its number", func() bool { i, _ := w.s.Item(b.ID); return i.Name == "b3.txt" && i.Parent == sub.ID })
	must(t, os.Rename(disk("Sub/b3.txt"), disk("b4.txt")))
	w.fs.Changed("Study/Docs/Sub") // and only where it was
	w.until("found nearby", func() bool { i, _ := w.s.Item(b.ID); return i.Name == "b4.txt" && i.Parent == docs.ID })
	must(t, os.Rename(disk("b4.txt"), disk("Sub/b3.txt")))
	w.fs.Changed("Study/Docs/Sub")
	w.until("and back", func() bool { i, _ := w.s.Item(b.ID); return i.Parent == sub.ID })
	w.news()

	// a folder that is deleted takes all with it, and all of it is said
	must(t, os.RemoveAll(disk("Sub")))
	w.fs.Changed("Study/Docs")
	w.until("gone", func() bool { _, err := w.s.Item(sub.ID); return err != nil })
	_, gone = w.news()
	for _, i := range []Item{sub, b, old, deep, c} {
		if !slices.Contains(gone, i.ID) {
			t.Errorf("%s isn't said to be gone", i.Name)
		}
	}
	// a file that is replaced by a folder is another item
	must(t, os.Remove(disk("z.txt")))
	must(t, os.Mkdir(disk("z.txt"), 0o755))
	w.fs.Changed("Study/Docs")
	w.until("a folder now", func() bool { _, err := w.s.Item(a.ID); return err != nil })
	if i := w.at("Study/Docs/z.txt"); !i.Dir || i.ID == a.ID {
		t.Errorf("%+v", i)
	}
	// a folder that isn't known isn't asked about
	asked := false
	w.fs.Before(func(_ context.Context, op, p string, _ int64) error {
		asked = asked || strings.HasPrefix(p, "Study/Docs/Never")
		return nil
	})
	w.fs.Changed("Study/Docs/Never")
	time.Sleep(2 * gather)
	if asked {
		t.Error("a folder nobody looked at was listed")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestAway(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "one", "Study/Docs/Sub/b.txt": "b"})
	docs, a := w.at("Study/Docs"), w.at("Study/Docs/a.txt")
	sub := w.at("Study/Docs/Sub")
	w.fs.SetOnline("Study", false)
	if got := names(w.ls(docs.ID)); !slices.Equal(got, []string{"Sub", "a.txt"}) {
		t.Error("a folder that is known:", got)
	}
	if _, _, err := w.s.Children(ctx, sub.ID, "", 0); !errors.Is(err, drive.ErrOffline) {
		t.Error("one that isn't:", err)
	}
	if _, err := w.s.Create(ctx, docs.ID, "new.txt", w.take("n"), mtime, nil); !errors.Is(err, drive.ErrOffline) {
		t.Error("storing something:", err)
	}
	if err := w.s.Remove(ctx, a.ID, a.Version, false); !errors.Is(err, drive.ErrOffline) {
		t.Error("deleting:", err)
	}
	w.write("Study/Docs/a.txt", "changed while away")
	w.fs.Changed("Study/Docs")
	time.Sleep(2 * gather)
	w.fs.SetOnline("Study", true)
	w.fs.Changed("Study/")
	select {
	case d := <-w.back:
		if d != "Study" {
			t.Error(d)
		}
	case <-time.After(5 * time.Second):
		t.Error("nobody heard that it is back")
	}
	w.until("what changed while it was away", func() bool { i, _ := w.s.Item(a.ID); return i.Size == 18 })
}

func TestNamesThatCollide(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/read.me": "1", "Study/Docs/caf\u00e9.txt": "2"})
	if _, err := os.Stat(filepath.Join(w.dir, "Study/Docs/READ.ME")); err == nil {
		t.Skip("this disk can't have both")
	}
	first := w.at("Study/Docs/read.me")
	w.write("Study/Docs/READ.ME", "3")
	w.write("Study/Docs/cafe\u0301.txt", "4")
	docs := w.at("Study/Docs")
	got := names(w.ls(docs.ID))
	if !slices.Equal(got, []string{"READ (2).ME", "cafe\u0301 (2).txt", "caf\u00e9.txt", "read.me"}) {
		t.Fatalf("%q", got)
	}
	second := w.at("Study/Docs/READ (2).ME")
	if w.read(second) != "3" || w.read(first) != "1" {
		t.Error("the wrong content")
	}
	// it is changed under its own name over there, and gets its name here once it can
	if _, _, err := w.s.Replace(ctx, second.ID, second.Version, w.take("33"), mtime, nil); err != nil {
		t.Fatal(err)
	}
	if w.onDisk("Study/Docs/READ.ME") != "33" || w.onDisk("Study/Docs/read.me") != "1" {
		t.Error("the wrong file was changed")
	}
	must(t, w.s.Remove(ctx, first.ID, first.Version, false))
	w.ls(docs.ID)
	if i, _ := w.s.Item(second.ID); i.Name != "READ.ME" {
		t.Error(i.Name)
	}
	// a new file whose name is taken in another case
	i, err := w.s.Create(ctx, docs.ID, "Read.Me", w.take("n"), mtime, nil)
	if err != nil || w.onDisk("Study/Docs/READ.ME") != "33" {
		t.Error(i, err, w.onDisk("Study/Docs/READ.ME"))
	}
}

func TestStoring(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "one"})
	docs, a := w.at("Study/Docs"), w.at("Study/Docs/a.txt")
	w.news()
	sent := int64(0)
	n, err := w.s.Create(ctx, docs.ID, "cafe\u0301.txt", w.take("new"), mtime, func(s, _ int64) { sent = s })
	if err != nil || n.Name != "caf\u00e9.txt" || n.Mtime != mtime || n.Parent != docs.ID || sent != 3 || w.onDisk("Study/Docs/caf\u00e9.txt") != "new" {
		t.Fatalf("%+v %v %d", n, err, sent)
	}
	if m, err := w.s.Create(ctx, docs.ID, "caf\u00e9.txt", w.take("new"), mtime, nil); err != nil || m.ID != n.ID {
		t.Errorf("the system does it again after a crash: %+v %v", m, err)
	}
	d, err := w.s.Create(ctx, docs.ID, "Folder", nil, 0, nil)
	if err != nil || !d.Dir {
		t.Fatal(d, err)
	}
	if e, err := w.s.Create(ctx, docs.ID, "Folder", nil, 0, nil); err != nil || e.ID != d.ID {
		t.Error("the same folder twice:", e, err)
	}
	// emptied, then grown
	i, other, err := w.s.Replace(ctx, a.ID, a.Version, w.take(""), mtime+1, nil)
	if err != nil || other || i.ID != a.ID || i.Size != 0 || w.onDisk("Study/Docs/a.txt") != "" {
		t.Fatalf("%+v %v %v", i, other, err)
	}
	big := strings.Repeat("0123456789", 1<<20)
	if i, other, err = w.s.Replace(ctx, a.ID, i.Version, w.take(big), mtime+2, nil); err != nil || other || w.onDisk("Study/Docs/a.txt") != big {
		t.Fatal(other, err)
	}
	if w.read(i) != big {
		t.Error("read back differently")
	}
	// moved and renamed at once
	m, err := w.s.Move(ctx, a.ID, d.ID, "b.txt", nil)
	if err != nil || m.ID != a.ID || m.Parent != d.ID || m.Name != "b.txt" || w.onDisk("Study/Docs/Folder/b.txt") != big {
		t.Fatalf("%+v %v", m, err)
	}
	if m2, err := w.s.Move(ctx, a.ID, d.ID, "b.txt", nil); err != nil || m2.Name != "b.txt" {
		t.Error("once more:", m2, err)
	}
	if err := w.s.Remove(ctx, d.ID, "", false); !errors.Is(err, drive.ErrNotEmpty) {
		t.Error("a folder that isn't empty:", err)
	}
	must(t, w.s.Remove(ctx, d.ID, "", true))
	must(t, w.s.Remove(ctx, d.ID, "", true)) // gone is gone
	if _, err := w.s.Item(a.ID); err == nil {
		t.Error("what was in it is still there")
	}
	for name, want := range map[string]error{".DS_Store": ErrJunk, "._x": ErrJunk, "a/b": drive.ErrName, "..": drive.ErrName} {
		if _, err := w.s.Create(ctx, docs.ID, name, w.take("x"), mtime, nil); !errors.Is(err, want) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := w.s.Create(ctx, Root, "x", nil, 0, nil); !errors.Is(err, drive.ErrFixed) {
		t.Error(err)
	}
	if _, err := w.s.Create(ctx, "4711", "x", nil, 0, nil); !errors.Is(err, ErrNoParent) {
		t.Error(err)
	}
	if _, err := w.s.Move(ctx, docs.ID, w.at("Attic/Docs").ID, "x", nil); !errors.Is(err, drive.ErrFixed) {
		t.Error("a shared folder was moved:", err)
	}
	if err := w.s.Remove(ctx, w.at("Study").ID, "", true); !errors.Is(err, drive.ErrFixed) {
		t.Error("a device was deleted:", err)
	}
	w.news()
	w.ls(docs.ID)
	if is, gone := w.news(); len(is)+len(gone) > 0 {
		t.Error("what was done from here is news:", is, gone)
	}
}

func TestTwoPeople(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "one"})
	docs, a := w.at("Study/Docs"), w.at("Study/Docs/a.txt")
	w.write("Study/Docs/a.txt", "theirs")
	i, other, err := w.s.Replace(ctx, a.ID, a.Version, w.take("mine"), mtime, nil)
	if err != nil || !other || i.ID != a.ID || i.Size != 6 {
		t.Fatalf("%+v %v %v", i, other, err)
	}
	if w.onDisk("Study/Docs/a.txt") != "theirs" || w.onDisk("Study/Docs/a (from Laptop).txt") != "mine" {
		t.Error("one of the two is lost")
	}
	if got := names(w.ls(docs.ID)); !slices.Equal(got, []string{"a (from Laptop).txt", "a.txt"}) {
		t.Error(got)
	}
	// two new files with one name
	w.write("Study/Docs/n.txt", "theirs")
	n, err := w.s.Create(ctx, docs.ID, "n.txt", w.take("mine"), mtime, nil)
	if err != nil || n.Name != "n (from Laptop).txt" || w.onDisk("Study/Docs/n.txt") != "theirs" || w.onDisk("Study/Docs/"+n.Name) != "mine" {
		t.Error(n, err)
	}
	// deleted there while it is changed here: the change brings it back
	must(t, os.Remove(filepath.Join(w.dir, "Study/Docs/a.txt")))
	if i, other, err = w.s.Replace(ctx, a.ID, i.Version, w.take("still mine"), mtime, nil); err != nil || other || i.ID != a.ID || w.onDisk("Study/Docs/a.txt") != "still mine" {
		t.Errorf("%+v %v %v", i, other, err)
	}
	// also when the system was told already that it is gone
	must(t, os.Remove(filepath.Join(w.dir, "Study/Docs/a.txt")))
	w.ls(docs.ID)
	if i, _, err = w.s.Replace(ctx, a.ID, i.Version, w.take("mine again"), mtime, nil); err != nil || i.ID != a.ID || w.onDisk("Study/Docs/a.txt") != "mine again" {
		t.Errorf("%+v %v", i, err)
	}
	// changed there while it is deleted here: it stays
	w.write("Study/Docs/a.txt", "theirs, newer")
	if err := w.s.Remove(ctx, a.ID, i.Version, false); !errors.Is(err, drive.ErrChanged) || w.onDisk("Study/Docs/a.txt") != "theirs, newer" {
		t.Error(err)
	}
	// the name it gets is taken there
	w.write("Study/Docs/b.txt", "b")
	b := w.at("Study/Docs/b.txt")
	w.write("Study/Docs/c.txt", "c")
	if m, err := w.s.Move(ctx, b.ID, docs.ID, "c.txt", nil); err != nil || m.Name != "c (from Laptop).txt" || w.onDisk("Study/Docs/c.txt") != "c" {
		t.Error(m, err)
	}
}

// A listing that was asked for before a change from here arrives after it.
func TestOldListing(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "one"})
	docs := w.at("Study/Docs")
	asked, go1 := make(chan bool), make(chan bool)
	var once sync.Once
	w.fs.Before(func(_ context.Context, op, p string, _ int64) error { return nil })
	slow := &slowList{FS: w.fs, wait: func(p string) {
		if p == "Study/Docs" {
			once.Do(func() { asked <- true; <-go1 })
		}
	}}
	w.s.fs = slow
	done := make(chan error)
	go func() { _, _, err := w.s.Children(ctx, docs.ID, "", 0); done <- err }()
	<-asked
	n, err := w.s.Create(ctx, docs.ID, "new.txt", w.take("n"), mtime, nil)
	must(t, err)
	close(go1)
	must(t, <-done)
	if _, err := w.s.Item(n.ID); err != nil {
		t.Error("an old listing made a new file disappear")
	}
	if _, gone := w.news(); len(gone) > 0 {
		t.Error("and the system was told so")
	}
}

type slowList struct {
	*localfs.FS
	wait func(string)
}

func (s *slowList) List(ctx context.Context, p string) ([]drive.Info, error) {
	l, err := s.FS.List(ctx, p)
	s.wait(p)
	return l, err
}

func TestToAnotherDevice(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/Trip/a.txt": "one", "Study/Docs/Trip/Deep/b.txt": "two", "Study/Docs/f.txt": "file"})
	to, trip, a, f := w.at("Attic/Docs"), w.at("Study/Docs/Trip"), w.at("Study/Docs/Trip/a.txt"), w.at("Study/Docs/f.txt")
	m, err := w.s.Move(ctx, f.ID, to.ID, f.Name, nil)
	if err != nil || m.ID != f.ID || m.Version != f.Version || w.onDisk("Attic/Docs/f.txt") != "file" || w.onDisk("Study/Docs/f.txt") == "file" {
		t.Fatalf("%+v %v", m, err)
	}
	// it breaks off in the middle, and the next try goes on
	broken := true
	w.fs.Before(func(_ context.Context, op, p string, _ int64) error {
		if op == "create" && strings.HasSuffix(p, "b.txt") && broken {
			return drive.ErrOffline
		}
		return nil
	})
	if _, err := w.s.Move(ctx, trip.ID, to.ID, "Trip", nil); !errors.Is(err, drive.ErrOffline) || w.onDisk("Study/Docs/Trip/a.txt") != "one" {
		t.Fatal(err, w.onDisk("Study/Docs/Trip/a.txt"))
	}
	broken = false
	if m, err = w.s.Move(ctx, trip.ID, to.ID, "Trip", nil); err != nil || m.Name != "Trip" {
		t.Fatalf("%+v %v", m, err)
	}
	if w.onDisk("Attic/Docs/Trip/a.txt") != "one" || w.onDisk("Attic/Docs/Trip/Deep/b.txt") != "two" || w.onDisk("Study/Docs/Trip/a.txt") == "one" {
		t.Error("not all of it arrived")
	}
	if p, _ := w.s.Path(a.ID); p != "Attic/Docs/Trip/a.txt" {
		t.Error(p)
	}
}

// A device that is renamed keeps its folder here.
func TestRenamedDevice(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "one"})
	w.s.fs = &keyed{FS: w.fs, keys: map[string]string{"Study": "k1", "Attic": "k2", "Office": "k1"}}
	study, a := w.at("Study"), w.at("Study/Docs/a.txt")
	w.news()
	must(t, os.Rename(filepath.Join(w.dir, "Study"), filepath.Join(w.dir, "Office")))
	w.fs.Changed("")
	w.until("the new name", func() bool { i, _ := w.s.Item(study.ID); return i.Name == "Office" })
	if _, gone := w.news(); len(gone) > 0 {
		t.Error(gone)
	}
	if p, _ := w.s.Path(a.ID); p != "Office/Docs/a.txt" {
		t.Error(p)
	}
}

type keyed struct {
	*localfs.FS
	keys map[string]string
}

func (k *keyed) Key(d string) string { return k.keys[d] }

func TestReadOnlyFolder(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/Fixed/a.txt": "one"})
	must(t, os.Chmod(filepath.Join(w.dir, "Study/Docs/Fixed"), 0o555))
	defer os.Chmod(filepath.Join(w.dir, "Study/Docs/Fixed"), 0o755)
	d, a := w.at("Study/Docs/Fixed"), w.at("Study/Docs/Fixed/a.txt")
	if !d.ReadOnly || !a.ReadOnly {
		t.Error(d, a)
	}
	if _, err := w.s.Create(ctx, d.ID, "x", w.take("x"), mtime, nil); !errors.Is(err, drive.ErrReadOnly) {
		t.Error(err)
	}
	if _, _, err := w.s.Replace(ctx, a.ID, a.Version, w.take("x"), mtime, nil); !errors.Is(err, drive.ErrReadOnly) {
		t.Error(err)
	}
}

// noted is an owner that keeps what arrived, as the real one does.
type noted struct {
	*localfs.FS
	got  int
	seen []string
}

func (n *noted) Create(ctx context.Context, p string, r io.Reader, size int64, m time.Time) (drive.Info, error) {
	src := r.(drive.Source)
	n.seen = append(n.seen, string(src.Note()))
	if n.got == 0 {
		b := make([]byte, 4)
		n.got, _ = io.ReadFull(r, b)
		src.Keep([]byte(`{"have":4}`))
		return drive.Info{}, drive.ErrOffline
	}
	_, _ = src.Seek(0, io.SeekStart)
	return n.FS.Create(ctx, p, r, size, m)
}

func TestBrokenUploadGoesOn(t *testing.T) {
	w := newWorld(t, nil)
	n := &noted{FS: w.fs}
	w.s.fs = n
	docs := w.at("Study/Docs")
	if _, err := w.s.Create(ctx, docs.ID, "big", w.take("0123456789"), mtime, nil); !errors.Is(err, drive.ErrOffline) {
		t.Fatal(err)
	}
	w.s.Close() // the computer is restarted in between
	w.open()
	w.s.fs = n
	if _, err := w.s.Create(ctx, docs.ID, "big", w.take("0123456789"), mtime, nil); err != nil || w.onDisk("Study/Docs/big") != "0123456789" {
		t.Fatal(err)
	}
	if !slices.Equal(n.seen, []string{"", `{"have":4}`}) {
		t.Errorf("%q", n.seen)
	}
}

// The answer to a change got lost, and the file was changed once more before the next try.
func TestLostAnswer(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "one"})
	a := w.at("Study/Docs/a.txt")
	l := &lossy{FS: w.fs, lose: true}
	w.s.fs = l
	if _, _, err := w.s.Replace(ctx, a.ID, a.Version, w.take("two"), mtime, nil); !errors.Is(err, drive.ErrTimeout) {
		t.Fatal(err)
	}
	l.lose = false
	i, other, err := w.s.Replace(ctx, a.ID, a.Version, w.take("three"), mtime+5, nil)
	if err != nil || other || i.Size != 5 || w.onDisk("Study/Docs/a.txt") != "three" {
		t.Errorf("%+v %v %v", i, other, err)
	}
}

type lossy struct {
	*localfs.FS
	lose bool
}

func (l *lossy) Replace(ctx context.Context, p string, r io.Reader, size int64, m time.Time, v drive.Version) (drive.Info, error) {
	i, err := l.FS.Replace(ctx, p, r, size, m, v)
	if l.lose && err == nil {
		return drive.Info{}, drive.ErrTimeout
	}
	return i, err
}

func TestHandler(t *testing.T) {
	big := strings.Repeat("abcdefgh", 1<<20) // more than one piece
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "one", "Study/Docs/big": big})
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.Handler = w.s.Handler(srv.Listener.Addr().String(), "secret")
	srv.Start()
	defer srv.Close()
	ask := func(method, path, auth string, body any, h ...string) (*http.Response, []byte) {
		t.Helper()
		var r io.Reader
		switch b := body.(type) {
		case nil:
		case string:
			r = strings.NewReader(b)
		default:
			j, _ := json.Marshal(b)
			r = bytes.NewReader(j)
		}
		q, _ := http.NewRequest(method, srv.URL+path, r)
		q.Header.Set("Authorization", "Bearer "+auth)
		for i := 0; i+1 < len(h); i += 2 {
			q.Header.Set(h[i], h[i+1])
			if h[i] == "Host" {
				q.Host = h[i+1]
			}
		}
		a, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Body.Close()
		b, _ := io.ReadAll(a.Body)
		return a, b
	}
	for _, x := range [][]string{{"wrong"}, {""}, {"secret", "Origin", "http://" + srv.Listener.Addr().String()}, {"secret", "Host", "evil.example"}} {
		if a, b := ask("GET", "/children?id=root", x[0], nil, x[1:]...); a.StatusCode != 403 || len(b) > 0 {
			t.Errorf("%q was let in: %d %s", x, a.StatusCode, b)
		}
	}
	f := w.at("Study/Docs/big")
	a, b := ask("GET", "/content?id="+f.ID, "secret", nil)
	var i Item
	j, _ := base64.StdEncoding.DecodeString(a.Header.Get("X-Item"))
	if json.Unmarshal(j, &i) != nil || i != f || string(b) != big {
		t.Errorf("%+v, %d bytes", i, len(b))
	}
	if _, b := ask("GET", "/content?id="+f.ID+"&from=4194300&size=10&version="+f.Version, "secret", nil); string(b) != big[4194300:4194310] {
		t.Errorf("%q", b)
	}
	if a, b := ask("GET", "/content?id="+f.ID+"&version=1.1", "secret", nil); a.StatusCode != 409 || !strings.Contains(string(b), `"changed"`) {
		t.Errorf("%d %s", a.StatusCode, b)
	}
	docs := w.at("Study/Docs")
	var took struct{ Content int64 }
	_, b = ask("POST", "/take", "secret", "content")
	must(t, json.Unmarshal(b, &took))
	_, b = ask("POST", "/create", "secret", map[string]any{"parent": docs.ID, "name": "n.txt", "content": took.Content, "mtime": mtime})
	ls := strings.Split(strings.TrimSpace(string(b)), "\n")
	var o outcome
	must(t, json.Unmarshal([]byte(ls[len(ls)-1]), &o))
	if o.Item == nil || o.Item.Name != "n.txt" || w.onDisk("Study/Docs/n.txt") != "content" {
		t.Errorf("%s", b)
	}
	if es, _ := os.ReadDir(filepath.Join(w.state, "spool")); len(es) != 0 {
		t.Error("content stays behind")
	}
	// what the owner has no place for stays here, also when it changes there
	_, _ = ask("POST", "/extra", "secret", map[string]any{"id": f.ID, "extra": "tags"})
	w.write("Study/Docs/big", "small")
	if _, b := ask("GET", "/find?parent="+docs.ID+"&name=BIG", "secret", nil); json.Unmarshal(b, &i) != nil || i.ID != f.ID || i.Extra != "tags" || i.Size != 5 {
		t.Errorf("%s", b)
	}
	w.fs.SetOnline("Study", false)
	if a, b := ask("GET", "/content?id="+f.ID, "secret", nil); a.StatusCode != 409 || string(b) != `{"error":"“Study” can’t be reached. It may be off or without a connection.","code":"offline"}`+"\n" {
		t.Errorf("%d %s", a.StatusCode, b)
	}
	w.s.SetWaiting([]byte(`[{"id":"x","parent":"` + docs.ID + `","name":"w.txt","size":5,"mtime":1}]`))
	if g := w.s.Outgoing(); len(g) != 1 || g[0].Path != "Study/Docs/w.txt" || g[0].State != "waiting" {
		t.Errorf("%+v", g)
	}
}

func TestManyFiles(t *testing.T) {
	files := map[string]string{}
	for i := range 5000 {
		files[fmt.Sprintf("Study/Docs/f%04d.txt", i)] = "x"
	}
	w := newWorld(t, files)
	docs := w.at("Study/Docs")
	began := time.Now()
	n, after := 0, ""
	for {
		is, next, err := w.s.Children(ctx, docs.ID, after, 700)
		must(t, err)
		n += len(is)
		if after = next; next == "" {
			break
		}
	}
	first := time.Since(began)
	began = time.Now()
	w.ls(docs.ID)
	t.Logf("5000 files: %v the first time, %v the second", first, time.Since(began))
	if n != 5000 || first > 10*time.Second {
		t.Error(n, first)
	}
	if is, gone := w.news(); len(is) < 5000 || len(gone) > 0 {
		t.Error(len(is), gone)
	}
}

func TestWhatIsLeft(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/same.txt": "same", "Study/Docs/Sub/changed.txt": "one", "Study/Docs/Only/x.txt": "x"})
	left := filepath.Join(t.TempDir(), "Netspline (date)")
	copied := func(p, c string) {
		i := w.at(p)
		f := filepath.Join(left, p)
		must(t, os.MkdirAll(filepath.Dir(f), 0o755))
		must(t, os.WriteFile(f, []byte(c), 0o644))
		if c != "one, changed" {
			must(t, os.Chtimes(f, time.UnixMilli(i.Mtime), time.UnixMilli(i.Mtime)))
		}
	}
	copied("Study/Docs/same.txt", "same")
	copied("Study/Docs/Only/x.txt", "x")
	must(t, os.WriteFile(filepath.Join(left, "Study/Docs/.DS_Store"), nil, 0o644))
	if w.s.Sort(left) {
		t.Error("everything was sent")
	}
	if _, err := os.Stat(left); err == nil {
		t.Error("the empty folder stays")
	}
	copied("Study/Docs/same.txt", "same")
	copied("Study/Docs/Sub/changed.txt", "one, changed")
	must(t, os.WriteFile(filepath.Join(left, "Study/Docs/new.txt"), []byte("new"), 0o644))
	if !w.s.Sort(left) {
		t.Error("two weren't sent")
	}
	var got []string
	_ = filepath.WalkDir(left, func(p string, e os.DirEntry, _ error) error {
		if !e.IsDir() {
			got = append(got, e.Name())
		}
		return nil
	})
	if slices.Sort(got); !slices.Equal(got, []string{"changed.txt", "new.txt"}) {
		t.Error(got)
	}
}

func TestPackages(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/x.txt": "x"})
	docs := w.at("Study/Docs")
	p, err := w.s.Create(ctx, docs.ID, "Doc.pages", nil, 0, nil)
	must(t, err)
	a, err := w.s.Create(ctx, p.ID, "Index.zip", w.take("one"), mtime, nil)
	must(t, err)
	d, err := w.s.Create(ctx, p.ID, "Data", nil, 0, nil)
	must(t, err)
	_, err = w.s.Create(ctx, d.ID, "p.jpg", w.take("picture"), mtime, nil)
	must(t, err)
	w.news()
	p, err = w.s.Seal(ctx, p.ID)
	if err != nil || !p.Package || p.Size != 10 || p.Version == "" {
		t.Fatalf("%+v %v", p, err)
	}
	if q, _ := w.s.Seal(ctx, p.ID); q != p {
		t.Errorf("it is another one now: %+v", q)
	}
	w.news()
	// something in it changes there: the system hears of the package, not of what is in it
	w.write("Study/Docs/Doc.pages/Data/p.jpg", "another picture")
	w.fs.Changed("Study/Docs/Doc.pages/Data")
	w.until("a new version of the package", func() bool { q, _ := w.s.Item(p.ID); return q.Version != p.Version && q.Size == 18 })
	is, gone := w.news()
	if len(is) != 1 || !is[p.ID].Package || len(gone) > 0 {
		t.Error(is, gone)
	}
	all, _, err := w.s.All("", 0)
	if err != nil || slices.ContainsFunc(all, func(i Item) bool { return i.ID == a.ID || i.ID == d.ID }) {
		t.Error("what is in it is told of", err)
	}
	// changed here from the version before: both stay
	into, other, err := w.s.Fill(ctx, p.ID, p.Version)
	if err != nil || !other || into.ID == p.ID || into.Name != "Doc (from Laptop).pages" {
		t.Errorf("%+v %v %v", into, other, err)
	}
	if m, err := w.s.Make(ctx, docs.ID, "Doc.pages"); err != nil || m.Name != "Doc (from Laptop).pages" || m.ID != into.ID {
		t.Errorf("a new one with that name, after the last try broke off: %+v %v", m, err)
	}
	_, err = w.s.Filled(ctx, into.ID)
	must(t, err)
	if m, err := w.s.Make(ctx, docs.ID, "Doc.pages"); err != nil || m.Name != "Doc (from Laptop 2).pages" {
		t.Errorf("one more: %+v %v", m, err)
	} else {
		w.news()
		in, err := w.s.Create(ctx, m.ID, "Contents", nil, 0, nil)
		must(t, err)
		if is, _ := w.news(); is[in.ID].ID != "" || is[m.ID].ID != "" {
			t.Error("the system hears of a package that isn't complete", is)
		}
		_, err = w.s.Filled(ctx, m.ID)
		must(t, err)
		if is, _ := w.news(); is[in.ID].ID != "" || !is[m.ID].Package {
			t.Error("and doesn't when it is", is)
		}
	}
	// from the version of now, with a break in the middle
	p = is[p.ID]
	for range 2 {
		into, other, err = w.s.Fill(ctx, p.ID, p.Version)
		if err != nil || other || into.ID != p.ID {
			t.Fatalf("%+v %v %v", into, other, err)
		}
		a, err = w.s.Item(a.ID)
		must(t, err)
		if a, other, err = w.s.Replace(ctx, a.ID, a.Version, w.take(fmt.Sprint("two", time.Now().UnixNano())), time.Now().UnixMilli(), nil); err != nil || other {
			t.Fatal(other, err)
		}
	}
	q, err := w.s.Filled(ctx, p.ID)
	if err != nil || q.Version == p.Version {
		t.Errorf("%+v %v", q, err)
	}
}
