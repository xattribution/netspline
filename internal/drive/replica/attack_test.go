package replica

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"netspline/internal/drive"
	"netspline/internal/drive/localfs"
)

// What an enemy or bad luck does: names nobody should use, and a program that is killed.

// oddFS is a device that says there is more in its folder Docs than there is.
type oddFS struct {
	*localfs.FS
	also []string
}

func (f oddFS) List(ctx context.Context, dir string) ([]drive.Info, error) {
	l, err := f.FS.List(ctx, dir)
	if err == nil && dir == "Study/Docs/In" {
		for _, n := range f.also {
			l = append(l, drive.Info{Name: n, Size: 4, Mtime: mtime})
		}
	}
	return l, err
}

func (w *world) reopen(f drive.FS) {
	w.Helper()
	w.s.Close()
	s, err := Open(f, Options{File: filepath.Join(w.state, "files.db"), Spool: filepath.Join(w.state, "spool"), DeviceName: "Laptop", Log: w.Logf})
	if err != nil {
		w.Fatal(err)
	}
	w.s = s
}

func TestNamesFromAnEnemy(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/In/a.txt": "a"})
	w.reopen(oddFS{w.fs, []string{"../../out.txt", "..", ".", "", "x/y", `x\y`, "nul\x00l", strings.Repeat("n", 256), "bad\xff", "a.txt", "._a.txt", ".DS_Store", "desktop.ini", "fine: name\n"}})
	in := w.at("Study/Docs/In")
	if got := names(w.ls(in.ID)); !slices.Equal(got, []string{"a.txt", "fine: name\n"}) {
		t.Errorf("the system is told of %q", got)
	}
	// moving the folder to another device would lose what can't be told
	_, err := w.s.Move(ctx, in.ID, w.at("Attic/Docs").ID, "In", nil)
	if err == nil || w.onDisk("Study/Docs/In/a.txt") != "a" {
		t.Error("the folder was moved without what is in it:", err)
	}
	if err := w.s.Remove(ctx, in.ID, "", false); !errors.Is(err, drive.ErrNotEmpty) {
		t.Error("it isn't empty:", err)
	}
	w.reopen(oddFS{w.fs, []string{".DS_Store"}})
	must(t, w.s.Remove(ctx, w.at("Study/Docs/In/a.txt").ID, "", false))
	if err := w.s.Remove(ctx, in.ID, "", false); err != nil {
		t.Error("only junk is in it:", err)
	}
}

// foldFS is a device like a Mac, where a.txt and A.txt are the same file.
type foldFS struct {
	*localfs.FS
	copies atomic.Int64
	cut    func(p string) bool
}

func (f *foldFS) real(p string) string {
	if !strings.HasPrefix(p, "Attic/") {
		return p
	}
	dir, n := p[:lastSlash(p)], p[lastSlash(p)+1:]
	l, _ := f.FS.List(ctx, dir)
	for _, i := range l {
		if fold(i.Name) == fold(n) {
			return join(dir, i.Name)
		}
	}
	return p
}
func (f *foldFS) Stat(ctx context.Context, p string) (drive.Info, error) {
	return f.FS.Stat(ctx, f.real(p))
}
func (f *foldFS) Create(ctx context.Context, p string, r io.Reader, n int64, m time.Time) (drive.Info, error) {
	f.copies.Add(1)
	if f.cut != nil && f.cut(p) {
		return drive.Info{}, drive.ErrOffline
	}
	return f.FS.Create(ctx, f.real(p), r, n, m)
}

func TestMovedToADeviceThatFoldsNames(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/In/a.txt": "one", "Study/Docs/In/A.txt": "two", "Study/Docs/In/a (2).txt": "three"})
	if w.onDisk("Study/Docs/In/a.txt") != "one" || w.onDisk("Study/Docs/In/A.txt") != "two" { // either may have been written last
		t.Skip("this disk folds names itself")
	}
	f := &foldFS{FS: w.fs}
	w.reopen(f)
	same := time.UnixMilli(mtime) // and they look the same
	for _, n := range []string{"a.txt", "A.txt"} {
		must(t, os.Chtimes(filepath.Join(w.dir, "Study/Docs/In", n), same, same))
	}
	i, err := w.s.Move(ctx, w.at("Study/Docs/In").ID, w.at("Attic/Docs").ID, "In", nil)
	must(t, err)
	var got []string
	es, _ := os.ReadDir(filepath.Join(w.dir, "Attic/Docs", i.Name))
	for _, e := range es {
		got = append(got, w.onDisk("Attic/Docs/"+i.Name+"/"+e.Name()))
	}
	if slices.Sort(got); i.Name != "In" || !slices.Equal(got, []string{"one", "three", "two"}) {
		t.Errorf("%s has %q", i.Name, got)
	}
	if n := f.copies.Load(); n != 3 {
		t.Errorf("%d copies of 3 files", n)
	}
}

// The program is killed in the middle of a move to another device.
func TestKilledWhileMoving(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/In/a.txt": "one", "Study/Docs/In/b.txt": "two", "Study/Docs/In/Sub/c.txt": "three"})
	f := &foldFS{FS: w.fs, cut: func(p string) bool { return strings.HasSuffix(p, "/b.txt") }}
	w.reopen(f)
	in, to := w.at("Study/Docs/In"), w.at("Attic/Docs")
	if _, err := w.s.Move(ctx, in.ID, to.ID, "In", nil); err == nil {
		t.Fatal("it wasn't cut")
	}
	w.reopen(w.fs)
	w.write("Study/Docs/In/a.txt", "one, changed meanwhile")
	i, err := w.s.Move(ctx, in.ID, to.ID, "In", nil)
	must(t, err)
	es, _ := os.ReadDir(filepath.Join(w.dir, "Attic/Docs"))
	if i.Name != "In" || len(es) != 1 {
		t.Errorf("it is %q now, and there are %v", i.Name, es)
	}
	if w.onDisk("Attic/Docs/In/a (2).txt") != "one, changed meanwhile" || w.onDisk("Attic/Docs/In/b.txt") != "two" || w.onDisk("Attic/Docs/In/Sub/c.txt") != "three" {
		t.Error("something is missing")
	}
	if _, err := os.Stat(filepath.Join(w.dir, "Study/Docs/In")); err == nil {
		t.Error("it is still where it was")
	}
}

// The program is killed while a package is written.
func TestKilledWhileFilling(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/x.txt": "x"})
	docs := w.at("Study/Docs")
	p, err := w.s.Make(ctx, docs.ID, "Doc.pages")
	must(t, err)
	_, err = w.s.Create(ctx, p.ID, "one", w.take("one"), mtime, nil)
	must(t, err)
	w.reopen(w.fs)
	q, err := w.s.Make(ctx, docs.ID, "Doc.pages")
	if must(t, err); q.ID != p.ID || q.Name != "Doc.pages" {
		t.Errorf("a second one was begun: %+v", q)
	}
	_, err = w.s.Create(ctx, p.ID, "two", w.take("two"), mtime, nil)
	must(t, err)
	p, err = w.s.Filled(ctx, p.ID)
	must(t, err)

	change := func(name, c string) {
		i := w.at("Study/Docs/Doc.pages/" + name)
		_, other, err := w.s.Replace(ctx, i.ID, i.Version, w.take(c), mtime+1, nil)
		if must(t, err); other {
			t.Error("a conflict in it")
		}
	}
	_, other, err := w.s.Fill(ctx, p.ID, p.Version)
	if must(t, err); other {
		t.Fatal("nobody else changed it")
	}
	change("one", "one, new")
	w.reopen(w.fs)
	if into, other, err := w.s.Fill(ctx, p.ID, p.Version); err != nil || other || into.ID != p.ID {
		t.Errorf("our own half counts as someone else's: %+v %v %v", into, other, err)
	}
	change("two", "two, new")
	w.reopen(w.fs)
	w.write("Study/Docs/Doc.pages/one", "theirs, while this was off")
	if into, other, err := w.s.Fill(ctx, p.ID, p.Version); err != nil || !other || into.ID == p.ID {
		t.Errorf("theirs would be written over: %+v %v %v", into, other, err)
	}
}

// The file became a folder over there while it was changed here.
func TestFileThatBecameAFolder(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/h.txt": "first"})
	h := w.at("Study/Docs/h.txt")
	must(t, os.Remove(filepath.Join(w.dir, "Study/Docs/h.txt")))
	w.write("Study/Docs/h.txt/in", "theirs")
	i, other, err := w.s.Replace(ctx, h.ID, h.Version, w.take("mine"), mtime, nil)
	must(t, err)
	if i.ID != h.ID || i.Dir || i.Name != "h (from Laptop).txt" || other || w.onDisk("Study/Docs/h (from Laptop).txt") != "mine" {
		t.Errorf("%+v %v", i, other)
	}
	if d := w.at("Study/Docs/h.txt"); !d.Dir || d.ID == h.ID {
		t.Errorf("the system can't make a folder of a file: %+v", d)
	}
}

// The system doesn't ask what is in a folder it made itself, so it has to be told.
func TestSomeoneElseUsesAFolderFromHere(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/There/old.txt": "old"})
	docs := w.at("Study/Docs")
	mine, err := w.s.Create(ctx, docs.ID, "Mine", nil, 0, nil)
	must(t, err)
	there, err := w.s.Create(ctx, docs.ID, "There", nil, 0, nil) // it is there already
	must(t, err)
	said := map[string]string{}
	hears := func(parent, name string) {
		w.Helper()
		w.until("the system hears of "+name, func() bool {
			is, _ := w.news()
			for _, i := range is {
				said[i.Name] = i.Parent
			}
			return said[name] == parent
		})
	}
	hears(there.ID, "old.txt")
	w.write("Study/Docs/Mine/theirs.txt", "theirs")
	w.fs.Changed("Study/Docs/Mine")
	hears(mine.ID, "theirs.txt")
}

// What was being sent into a package when the program was killed has arrived, and isn't someone else's.
func TestKilledBeforeTheAnswer(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/Doc.pages/one": "one", "Study/Docs/Doc.pages/two": "two"})
	p, err := w.s.Seal(ctx, w.at("Study/Docs/Doc.pages").ID)
	must(t, err)
	_, _, err = w.s.Fill(ctx, p.ID, p.Version)
	must(t, err)
	one := w.at("Study/Docs/Doc.pages/one")
	w.s.fs = &lostFS{FS: w.fs}
	if _, _, err := w.s.Replace(ctx, one.ID, one.Version, w.take("one, new"), mtime, nil); err == nil || w.onDisk("Study/Docs/Doc.pages/one") != "one, new" {
		t.Fatal("the answer wasn't lost", err)
	}
	w.reopen(w.fs)
	if into, other, err := w.s.Fill(ctx, p.ID, p.Version); err != nil || other || into.ID != p.ID {
		t.Errorf("our own file counts as someone else's: %+v %v %v", into, other, err)
	}
}

// lostFS stores what it is given and never says so.
type lostFS struct{ *localfs.FS }

func (f *lostFS) Replace(ctx context.Context, p string, r io.Reader, n int64, m time.Time, v drive.Version) (drive.Info, error) {
	_, _ = f.FS.Replace(ctx, p, r, n, m, v)
	return drive.Info{}, drive.ErrOffline
}

// A device comes back, and a folder on it changed: that is two reasons to look at the folder.
func TestLookedAtTwiceAtOnce(t *testing.T) {
	w := newWorld(t, map[string]string{"Study/Docs/a.txt": "a"})
	docs := w.at("Study/Docs")
	w.write("Study/Docs/b.txt", "b")
	n, _ := parseID(docs.ID)
	for i := range 20 { // which of the two is ready first is chance
		w.write(fmt.Sprintf("Study/Docs/b%d.txt", i), "b")
		must(t, w.s.look(ctx, n, n))
	}
	if got := names(w.ls(docs.ID)); len(got) != 22 || slices.ContainsFunc(got, func(n string) bool { return strings.Contains(n, "(2)") }) {
		t.Errorf("%q", got)
	}
}
