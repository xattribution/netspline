package replica

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"crypto/sha256"

	"netspline/internal/drive"

	"golang.org/x/text/unicode/norm"
)

const (
	opLimit   = 20 * time.Second // to make a folder, rename or delete
	sendFirst = time.Minute      // before the first sign that a file is arriving
	sendStall = 3 * time.Minute  // and between two of them
)

func limited[T any](s *Store, ctx context.Context, p string, first, stall time.Duration, f func(context.Context) (T, error)) (T, error) {
	return drive.Limited(ctx, func() bool { on, _ := s.fs.Online(p); return on }, first, stall, f)
}

func (s *Store) stat(ctx context.Context, p string) (drive.Info, error) {
	return limited(s, ctx, p, opLimit, opLimit, func(ctx context.Context) (drive.Info, error) { return s.fs.Stat(ctx, p) })
}

// listed is list with a limit on how long it takes.
func (s *Store) listed(ctx context.Context, p string) (l []drive.Info, odd int, err error) {
	l, err = limited(s, ctx, p, opLimit, opLimit, func(ctx context.Context) ([]drive.Info, error) {
		l, n, err := s.list(ctx, p)
		if err == nil {
			odd = n
		}
		return l, err
	})
	return l, odd, err
}

// begin says that paths are being changed from here: what a look at their folders finds
// about them until end isn't to be believed.
func (s *Store) begin(paths ...string) (end func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range paths {
		s.working[p]++
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, p := range paths {
			if s.working[p]--; s.working[p] == 0 {
				delete(s.working, p)
			}
			d := ""
			if i := lastSlash(p); i >= 0 {
				d = p[:i]
			}
			if r, ok := s.at(d); ok {
				s.gens[r.id]++
			}
		}
	}
}

func lastSlash(p string) int {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return i
		}
	}
	return -1
}

// newName checks a name that is given here.
func newName(n string) (string, error) {
	n = norm.NFC.String(n) // what most other systems write
	switch {
	case !drive.GoodName(n):
		return "", drive.ErrName
	case drive.JunkName(n):
		return "", ErrJunk
	}
	return n, nil
}

// into is the path of a folder something is put in.
func (s *Store) into(parent string) (int64, string, error) {
	n, ok := parseID(parent)
	if !ok {
		return 0, "", ErrNoParent
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.get(n)
	if err != nil {
		return 0, "", ErrNoParent
	}
	w, err := s.placeOf(n)
	if err != nil {
		return 0, "", ErrNoParent
	}
	switch {
	case !r.dir:
		return 0, "", drive.ErrNotDir
	case w.depth < 2:
		return 0, "", drive.ErrFixed
	case w.ro:
		return 0, "", drive.ErrReadOnly
	}
	p, err := s.path(n)
	return n, p, err
}

var errOdd = errors.New("something in this folder has a name that can't be used on another device, so it can only be moved on its own device")

// ErrNoParent says that the folder something should go in is gone.
var ErrNoParent = errors.New("the folder this belongs in is gone")

// mine is an item that may be changed, and where it is.
func (s *Store) mine(id string) (row, string, error) {
	n, ok := parseID(id)
	if !ok || n == rootID {
		return row{}, "", drive.ErrFixed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.any(n)
	if err != nil {
		return r, "", err
	}
	w, err := s.placeOf(r.parent)
	switch {
	case err != nil:
		return r, "", err
	case w.depth < 2:
		return r, "", drive.ErrFixed
	case w.ro || r.ro:
		return r, "", drive.ErrReadOnly
	}
	p, err := s.path(n)
	return r, p, err
}

// put writes down what was stored: at a row that is known, or at the one with that name, or
// at a new one.
func (s *Store) put(id, parent int64, i drive.Info) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out row
	err := s.change(func(tx *sql.Tx) error {
		at, err := find(tx, `parent=? AND name=? AND gone=0`, parent, i.Name)
		if err != nil {
			return err
		}
		r := row{}
		if id != 0 {
			rs, err := find(tx, `id=?`, id)
			if err != nil {
				return err
			}
			if len(rs) == 0 {
				return drive.ErrNotExist
			}
			r = rs[0]
			for _, o := range at { // what was there before is replaced
				if o.id != id {
					if err := s.drop(tx, o); err != nil {
						return err
					}
				}
			}
		} else if len(at) > 0 && at[0].dir == i.Dir {
			r = at[0]
		}
		if r.name != i.Name || r.parent != parent || r.gone {
			r.shown = ""
		}
		r.parent, r.name, r.dir, r.size, r.mtime, r.gone, r.seq = parent, i.Name, i.Dir, i.Size, i.Mtime, false, s.next()
		if !i.Dir {
			r.fid = i.ID
			if dev := s.deviceRow(parent); i.ID != "" {
				r.fid = fidOf(dev, i)
			}
		}
		if r.id == 0 {
			err = r.add(tx)
		} else {
			err = r.save(tx)
		}
		if err == nil {
			err = s.names(tx, parent)
		}
		out = r
		return err
	})
	if err != nil {
		return Item{}, err
	}
	r, err := s.get(out.id)
	if err != nil {
		return Item{}, err
	}
	return s.item(r)
}

// ---------- content on its way ----------

// Upload is content that was handed over and isn't on its owner yet.
type Upload struct {
	ID    int64
	file  string
	size  int64
	sum   string
	mtime int64

	mu   sync.Mutex
	sent int64
	show func(sent, size int64)
}

func (s *Store) clearSpool() error {
	if err := os.RemoveAll(s.opt.Spool); err != nil {
		return err
	}
	return os.MkdirAll(s.opt.Spool, 0o700)
}

// Take reads content the system hands over and keeps it until it is sent, or Drop.
func (s *Store) Take(r io.Reader, size int64) (*Upload, error) {
	f, err := os.CreateTemp(s.opt.Spool, "")
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), r)
	if err == nil && n != size {
		err = io.ErrUnexpectedEOF
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextUp++
	u := &Upload{ID: s.nextUp, file: f.Name(), size: n, sum: hex.EncodeToString(h.Sum(nil))}
	s.ups[u.ID] = u
	return u, nil
}

// Taken finds content again.
func (s *Store) Taken(id int64) (*Upload, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.ups[id]
	return u, ok
}

// Drop forgets content.
func (s *Store) Drop(u *Upload) {
	s.mu.Lock()
	delete(s.ups, u.ID)
	s.mu.Unlock()
	_ = os.Remove(u.file)
}

func (u *Upload) count(n int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.sent = n
	if u.show != nil {
		u.show(n, u.size)
	}
}

// source reads an upload for its owner. It is a drive.Source: a try that broke off goes on
// where it stopped, also when the system hands the same content over once more.
type source struct {
	s    *Store
	ctx  context.Context
	u    *Upload
	path string
	f    *os.File
	off  int64
}

func (r *source) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.f.ReadAt(p, r.off) // not Read: a try that was given up may still be at it
	if n > 0 {
		err = nil
	}
	r.off += int64(n)
	r.u.count(r.off)
	drive.Progress(r.ctx)
	return n, err
}

func (r *source) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		off += r.off
	case io.SeekEnd:
		off += r.u.size
	}
	if off < 0 || off > r.u.size {
		return 0, errors.New("outside of the file")
	}
	r.off = off
	r.u.count(off)
	return off, nil
}

func (r *source) Note() []byte {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	var note string
	_ = r.s.db.QueryRow(`SELECT note FROM sending WHERE path=? AND sum=? AND mtime=?`, r.path, r.u.sum, r.u.mtime).Scan(&note)
	return []byte(note)
}

func (r *source) Keep(note []byte) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if r.ctx.Err() != nil {
		return
	}
	_, _ = r.s.db.Exec(`UPDATE sending SET note=?,at=? WHERE path=? AND sum=? AND mtime=?`, string(note), stamp(), r.path, r.u.sum, r.u.mtime)
}

// trying notes what is about to be sent to a path, and returns what was sent there before
// without an answer, if that was something else.
func (s *Store) trying(ctx context.Context, p string, u *Upload) (before *drive.Version) {
	s.mu.Lock()
	var sum, note string
	var v drive.Version
	err := s.db.QueryRow(`SELECT sum,note,size,mtime FROM sending WHERE path=?`, p).Scan(&sum, &note, &v.Size, &v.Mtime)
	if err == nil && sum == u.sum && v.Mtime == u.mtime {
		s.mu.Unlock()
		return nil
	}
	_, _ = s.db.Exec(`INSERT OR REPLACE INTO sending(path,sum,note,size,mtime,at) VALUES(?,?,'',?,?,?)`, p, u.sum, u.size, u.mtime, stamp())
	_, _ = s.db.Exec(`DELETE FROM sending WHERE at<?`, stamp()-14*24*3600)
	s.mu.Unlock()
	if err != nil {
		return nil
	}
	if f, ok := s.fs.(drive.Forgetter); ok && note != "" {
		f.Forget(ctx, p, []byte(note))
	}
	return &v
}

func (s *Store) sentIt(p string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.db.Exec(`DELETE FROM sending WHERE path=?`, p)
}

// deliver stores content at p on its owner. base is the version it replaces, nil for a new
// file. If someone else changed the file, both stay: this one gets another name, which is in
// what is returned.
func (s *Store) deliver(ctx context.Context, p string, u *Upload, base *drive.Version) (drive.Info, error) {
	f, err := os.Open(u.file)
	if err != nil {
		return drive.Info{}, err
	}
	defer f.Close()
	mine := drive.Version{Size: u.size, Mtime: u.mtime}
	store := func(p string, base *drive.Version) (drive.Info, error) {
		i, err := limited(s, ctx, p, sendFirst, sendStall, func(ctx context.Context) (drive.Info, error) {
			r := &source{s: s, ctx: ctx, u: u, path: p, f: f}
			if base != nil {
				return s.fs.Replace(ctx, p, r, u.size, time.UnixMilli(u.mtime), *base)
			}
			return s.fs.Create(ctx, p, r, u.size, time.UnixMilli(u.mtime))
		})
		if err == nil {
			if i.Version() == (drive.Version{}) {
				i.Size, i.Mtime = u.size, u.mtime
			}
			s.sentIt(p)
			i.Name = p[lastSlash(p)+1:]
		}
		return i, err
	}
	before := s.trying(ctx, p, u)
	for try := 0; try < 4; try++ {
		i, err := store(p, base)
		if err == nil {
			return i, nil
		}
		if !errors.Is(err, drive.ErrExist) && !errors.Is(err, drive.ErrChanged) && !errors.Is(err, drive.ErrIsDir) && !(errors.Is(err, drive.ErrNotExist) && base != nil) {
			return drive.Info{}, err
		}
		cur, serr := s.stat(ctx, p)
		switch {
		case errors.Is(serr, drive.ErrNotExist):
			if base == nil {
				return drive.Info{}, err
			}
			base = nil // deleted there: the change brings the file back
			continue
		case serr != nil:
			return drive.Info{}, serr
		case !cur.Dir && cur.Version() == mine: // an earlier try got there
			s.sentIt(p)
			cur.Name = p[lastSlash(p)+1:]
			return cur, nil
		case !cur.Dir && before != nil && cur.Version() == *before:
			base, before = before, nil // an earlier state of this same change
			continue
		}
		break
	}
	s.sentIt(p)
	dir, name := p[:lastSlash(p)], p[lastSlash(p)+1:]
	for n := 1; n < 100; n++ {
		q := join(dir, drive.ConflictName(name, s.opt.DeviceName, n))
		s.trying(ctx, q, u)
		i, err := store(q, nil)
		if errors.Is(err, drive.ErrExist) {
			if cur, serr := s.stat(ctx, q); serr == nil && cur.Version() == mine {
				s.sentIt(q)
				cur.Name = q[lastSlash(q)+1:]
				return cur, nil
			}
			s.sentIt(q)
			continue
		}
		if err == nil {
			s.opt.Log("files: a file changed in two places; the version from here was saved next to it")
		}
		return i, err
	}
	return drive.Info{}, drive.ErrExist
}

// ---------- changing ----------

// Create stores something new. u is nil for a folder. A folder that is there already is that
// folder, and a file that is there already keeps its name: the new one gets another.
func (s *Store) Create(ctx context.Context, parent, name string, u *Upload, mtime int64, show func(sent, size int64)) (Item, error) {
	name, err := newName(name)
	if err != nil {
		return Item{}, err
	}
	dir, dp, err := s.into(parent)
	if err != nil {
		return Item{}, err
	}
	p := join(dp, s.realName(dir, name))
	defer s.begin(p)()
	if u == nil {
		old := false
		i, err := limited(s, ctx, p, opLimit, opLimit, func(ctx context.Context) (drive.Info, error) { return s.fs.Mkdir(ctx, p) })
		if errors.Is(err, drive.ErrExist) {
			if i, err = s.stat(ctx, p); err == nil && !i.Dir {
				err = drive.ErrExist
			}
			old = err == nil
		}
		if err != nil {
			return Item{}, s.lostParent(ctx, dir, err)
		}
		i.Name, i.Dir, i.Size = p[lastSlash(p)+1:], true, 0
		item, err := s.put(0, dir, i)
		if n, ok := parseID(item.ID); ok && err == nil {
			// The system won't ask what is in it: it made the folder. So from here on it is told.
			s.mu.Lock()
			_, err = s.db.Exec(`UPDATE items SET listed=max(listed,?),stale=max(stale,?) WHERE id=?`, stamp(), old, n)
			s.mu.Unlock()
			if old {
				go func() { _ = s.look(s.ctx, n) }()
			}
		}
		return item, err
	}
	u.mu.Lock()
	u.mtime, u.show = mtime, show
	u.mu.Unlock()
	i, err := s.deliver(ctx, p, u, nil)
	if err != nil {
		return Item{}, s.lostParent(ctx, dir, err)
	}
	return s.put(0, dir, i)
}

// realName is what a name in a folder is called on its device: the system can mean one that
// has a number only here.
func (s *Store) realName(dir int64, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, err := s.rows(`parent=? AND gone=0 AND shown=? AND name<>shown`, dir, name)
	if err == nil && len(rs) == 1 {
		return rs[0].name
	}
	return name
}

// lostParent finds out whether something couldn't be stored because its folder is gone.
func (s *Store) lostParent(ctx context.Context, dir int64, err error) error {
	if !errors.Is(err, drive.ErrNotExist) {
		return err
	}
	s.mu.Lock()
	was, _ := s.path(dir)
	r, gerr := s.get(dir)
	s.mu.Unlock()
	if gerr == nil {
		_ = s.look(ctx, r.parent)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.get(dir); err != nil {
		return ErrNoParent
	}
	if now, err := s.path(dir); err != nil || now != was {
		return ErrBusy
	}
	return ErrBusy
}

// Replace stores a new content of a file that had the version base. other is set if someone
// else had changed the file: then the item is theirs, and this content is next to it.
func (s *Store) Replace(ctx context.Context, id, base string, u *Upload, mtime int64, show func(sent, size int64)) (item Item, other bool, err error) {
	r, p, err := s.mine(id)
	if err != nil {
		return Item{}, false, err
	}
	if r.dir {
		return Item{}, false, drive.ErrIsDir
	}
	v, ok := parseVersion(base)
	if !ok {
		v = drive.Version{Size: r.size, Mtime: r.mtime}
	}
	defer s.begin(p)()
	u.mu.Lock()
	u.mtime, u.show = mtime, show
	u.mu.Unlock()
	i, err := s.deliver(ctx, p, u, &v)
	if err != nil {
		return Item{}, false, s.lostParent(ctx, r.parent, err)
	}
	if i.Name == r.name {
		item, err = s.put(r.id, r.parent, i)
		return item, false, err
	}
	cur, err := s.stat(ctx, p)
	if errors.Is(err, drive.ErrNotExist) || err == nil && cur.Dir {
		// Theirs went, or is a folder now. A file can't become one, so this item is ours, under
		// its new name, and what they have is another item.
		go func() { _ = s.look(s.ctx, r.parent) }()
		item, err = s.put(r.id, r.parent, i)
		return item, false, err
	}
	if err != nil {
		return Item{}, false, err
	}
	if _, err := s.put(0, r.parent, i); err != nil {
		return Item{}, false, err
	}
	cur.Name = r.name
	item, err = s.put(r.id, r.parent, cur)
	return item, true, err
}

// Move renames an item, or puts it in another folder, also on another device.
func (s *Store) Move(ctx context.Context, id, parent, name string, show func(sent, size int64)) (Item, error) {
	r, from, err := s.mine(id)
	if err != nil {
		return Item{}, err
	}
	if r.gone {
		return Item{}, drive.ErrNotExist
	}
	dir, dp, err := s.into(parent)
	if err != nil {
		return Item{}, err
	}
	if norm.NFC.String(name) == norm.NFC.String(r.shown) {
		name = r.name // only the folder is another
	} else if name, err = newName(name); err != nil {
		return Item{}, err
	}
	if dir == r.parent && name == r.name {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.item(r)
	}
	for n := 0; n < 100; n++ {
		as := name
		if n > 0 {
			as = drive.ConflictName(name, s.opt.DeviceName, n)
		}
		to := join(dp, as)
		if to == from {
			break
		}
		i, err := s.moveTo(ctx, r, from, to, show)
		if errors.Is(err, drive.ErrExist) {
			continue
		}
		if err != nil {
			return Item{}, s.lostParent(ctx, dir, err)
		}
		i.Name = as
		return s.put(r.id, dir, i)
	}
	return Item{}, drive.ErrExist
}

func (s *Store) moveTo(ctx context.Context, r row, from, to string, show func(sent, size int64)) (drive.Info, error) {
	defer s.begin(from, to)()
	i := drive.Info{Dir: r.dir, Size: r.size, Mtime: r.mtime}
	err := drive.ErrCrossDevice
	if deviceOf(from) == deviceOf(to) {
		_, err = limited(s, ctx, from, opLimit, time.Hour, func(ctx context.Context) (struct{}, error) { return struct{}{}, s.fs.Rename(ctx, from, to) })
	}
	switch {
	case errors.Is(err, drive.ErrCrossDevice):
		return s.carry(ctx, r, from, to, show)
	case errors.Is(err, drive.ErrNotExist): // done already, and only the answer was lost?
		if cur, serr := s.stat(ctx, to); serr == nil && same(r, cur) {
			if _, serr = s.stat(ctx, from); errors.Is(serr, drive.ErrNotExist) {
				return cur, nil
			}
		}
		_ = s.look(ctx, r.parent)
	}
	return i, err
}

// Remove puts an item in its owner's trash. A file must still be the version base, and a
// folder empty unless all is set.
func (s *Store) Remove(ctx context.Context, id, base string, all bool) error {
	r, p, err := s.mine(id)
	if errors.Is(err, drive.ErrNotExist) || err == nil && r.gone {
		return nil
	}
	if err != nil {
		return err
	}
	defer s.begin(p)()
	if v, ok := parseVersion(base); ok && !r.dir {
		cur, err := s.stat(ctx, p)
		if err == nil && (cur.Dir || cur.Version() != v) {
			go func() { _ = s.look(s.ctx, r.parent) }()
			return drive.ErrChanged
		}
		if err != nil && !errors.Is(err, drive.ErrNotExist) {
			return err
		}
	}
	if r.dir && !all {
		l, odd, err := s.listed(ctx, p)
		if err != nil && !errors.Is(err, drive.ErrNotExist) {
			return err
		}
		if len(l)+odd > 0 {
			return drive.ErrNotEmpty
		}
	}
	_, err = limited(s, ctx, p, opLimit, opLimit, func(ctx context.Context) (struct{}, error) { return struct{}{}, s.fs.Remove(ctx, p) })
	if err != nil && !errors.Is(err, drive.ErrNotExist) {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.change(func(tx *sql.Tx) error { return s.drop(tx, r) })
}

// ---------- to another device ----------

// carry copies something to another device and then deletes it where it was. If that breaks
// off, the next try goes on: what arrived is recognized by its size and time.
func (s *Store) carry(ctx context.Context, r row, from, to string, show func(sent, size int64)) (drive.Info, error) {
	s.mu.Lock()
	resumed := s.moving[r.id] == to
	s.note(s.moving, "move", r.id, to)
	s.mu.Unlock()
	if !resumed {
		if _, err := s.stat(ctx, to); err == nil {
			s.mu.Lock()
			s.note(s.moving, "move", r.id, "")
			s.mu.Unlock()
			return drive.Info{}, drive.ErrExist
		} else if !errors.Is(err, drive.ErrNotExist) {
			return drive.Info{}, err
		}
	}
	var i drive.Info
	var err error
	if r.dir {
		i, err = s.carryDir(ctx, from, to)
	} else {
		i, err = s.carryFile(ctx, from, to, drive.Version{Size: r.size, Mtime: r.mtime}, show)
	}
	if err != nil {
		return i, err
	}
	if _, err := limited(s, ctx, from, opLimit, opLimit, func(ctx context.Context) (struct{}, error) { return struct{}{}, s.fs.Remove(ctx, from) }); err != nil && !errors.Is(err, drive.ErrNotExist) {
		return i, err
	}
	s.mu.Lock()
	s.note(s.moving, "move", r.id, "")
	s.mu.Unlock()
	return i, nil
}

func (s *Store) carryDir(ctx context.Context, from, to string) (drive.Info, error) {
	l, odd, err := s.listed(ctx, from)
	if err != nil {
		return drive.Info{}, err
	}
	if odd > 0 { // it would be left behind, and deleted with the folder
		return drive.Info{}, errOdd
	}
	i, err := limited(s, ctx, to, opLimit, opLimit, func(ctx context.Context) (drive.Info, error) { return s.fs.Mkdir(ctx, to) })
	if errors.Is(err, drive.ErrExist) {
		i, err = s.stat(ctx, to)
	}
	if err != nil {
		return drive.Info{}, err
	}
	// Two names that differ in case only can't both be in a folder of every device.
	slices.SortFunc(l, func(a, b drive.Info) int { return strings.Compare(a.Name, b.Name) })
	taken := make(map[string]bool, len(l))
	for _, x := range l {
		taken[x.Name] = true
	}
	folds := make(map[string]bool, len(l))
	for _, x := range l {
		for as, k := x.Name, 2; ; k++ {
			if !folds[fold(as)] {
				folds[fold(as)] = true
				if x.Dir {
					_, err = s.carryDir(ctx, join(from, x.Name), join(to, as))
				} else {
					_, err = s.carryFile(ctx, join(from, x.Name), join(to, as), x.Version(), nil)
				}
				// an earlier try can have left another version of it there
				if !errors.Is(err, drive.ErrExist) || k > 100 {
					break
				}
			}
			for as = numbered(x.Name, k); taken[as]; k++ {
				as = numbered(x.Name, k+1)
			}
		}
		if err != nil {
			return drive.Info{}, err
		}
	}
	return i, nil
}

func (s *Store) carryFile(ctx context.Context, from, to string, v drive.Version, show func(sent, size int64)) (drive.Info, error) {
	if i, err := s.stat(ctx, to); err == nil && !i.Dir && i.Version() == v {
		return i, nil
	}
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(s.copyOut(ctx, from, v, 0, v.Size, pw)) }()
	u, err := s.Take(pr, v.Size)
	_ = pr.CloseWithError(errors.New("ended"))
	if err != nil {
		return drive.Info{}, err
	}
	defer s.Drop(u)
	u.mtime, u.show = v.Mtime, show
	f, err := os.Open(filepath.Clean(u.file))
	if err != nil {
		return drive.Info{}, err
	}
	defer f.Close()
	s.trying(ctx, to, u)
	i, err := limited(s, ctx, to, sendFirst, sendStall, func(ctx context.Context) (drive.Info, error) {
		return s.fs.Create(ctx, to, &source{s: s, ctx: ctx, u: u, path: to, f: f}, u.size, time.UnixMilli(u.mtime))
	})
	if err == nil {
		s.sentIt(to)
		if i.Version() == (drive.Version{}) {
			i.Size, i.Mtime = v.Size, v.Mtime
		}
	}
	return i, err
}
