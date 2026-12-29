// Package replica gives the files of every device to a system that keeps its own copies of
// them, the way Apple's File Provider does. The system asks what is in a folder, fetches
// what is opened, hands over what was changed, and asks what is new since it last asked.
//
// Such a system knows files by an identifier that has to stay when they are renamed or
// moved. The Store keeps those, for every folder that was ever looked at, with a number that
// grows with each change. It is a memory of what the system was told, not a cache: if it is
// lost, everything is told again with new identifiers.
package replica

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"netspline/internal/drive"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	_ "modernc.org/sqlite"
)

// Root is the identifier of the top, whose content is the devices.
const Root = "root"

const rootID = 1

// Item is a file or folder as the system sees it.
type Item struct {
	ID       string `json:"id"`
	Parent   string `json:"parent"`
	Name     string `json:"name"`
	Dir      bool   `json:"dir,omitempty"`
	Size     int64  `json:"size"`
	Mtime    int64  `json:"mtime"`           // milliseconds since 1970
	Version  string `json:"version"`         // of the content
	Meta     string `json:"meta"`            // of everything else
	ReadOnly bool   `json:"ro,omitempty"`    // it, and what is in it, can't be changed
	Fixed    bool   `json:"fixed,omitempty"` // a device or shared folder: not renamed, moved or deleted here
	Device   bool   `json:"device,omitempty"`
	Package  bool   `json:"package,omitempty"` // a folder that the system hands over and fetches as one file
	Extra    string `json:"extra,omitempty"`   // what the system keeps with it on this computer, such as tags
}

var (
	// ErrExpired says that the changes since an anchor can't be told: start over.
	ErrExpired = errors.New("the list of changes starts later than that")
	// ErrBusy says that something came in between, and the same call works soon.
	ErrBusy = errors.New("the file is being changed; it is tried again")
	// ErrJunk is for files that systems leave everywhere and that stay on this computer.
	ErrJunk = errors.New("files like this one stay on this computer")
	// ErrDenied is for a folder that is there and can't be looked into.
	ErrDenied = errors.New("this folder can't be opened on its device")
)

// Keyer is an FS that knows its devices by more than their names.
type Keyer interface{ Key(device string) string }

// Options say how a Store works.
type Options struct {
	File       string // the database
	Spool      string // a folder for content on its way
	DeviceName string // for "report (from Laptop).docx"
	Log        func(format string, args ...any)
	Trace      bool         // log every call, without names
	Waits      func()       // what waits to be sent is different
	Changed    func()       // the system should ask what is new
	Back       func(string) // a device can be reached again: what failed because of it can be tried again
}

// Store is safe for many goroutines.
type Store struct {
	fs  drive.FS
	opt Options
	db  *sql.DB
	q   querier // db, or the change that is being written

	mu      sync.Mutex
	epoch   string
	seq     int64
	told    int64                         // the last change the system was told of
	gens    map[int64]int                 // by folder: something was changed from here
	working map[string]int                // paths that are being changed from here
	ticket  int64                         // counts the looks at folders
	looked  map[int64]int64               // by folder: the ticket of the latest that was written down
	filling map[int64]string              // packages that are being written, and the version they had
	broke   map[int64]map[string][]string // of those, the ones an earlier run didn't finish, and what their files may be if nobody else was there
	moving  map[int64]string              // copies to another device that didn't finish
	ups     map[int64]*Upload
	nextUp  int64
	wait    waits

	news chan string
	ctx  context.Context
	end  context.CancelFunc
	wg   sync.WaitGroup
}

// Open opens the store and begins to follow what changes on the devices.
func Open(f drive.FS, opt Options) (*Store, error) {
	if opt.Log == nil {
		opt.Log = func(string, ...any) {}
	}
	if opt.Changed == nil {
		opt.Changed = func() {}
	}
	if opt.Waits == nil {
		opt.Waits = func() {}
	}
	if opt.Back == nil {
		opt.Back = func(string) {}
	}
	db, err := openDB(opt.File)
	if err != nil {
		return nil, fmt.Errorf("the list of files can't be opened: %w", err)
	}
	s := &Store{fs: f, opt: opt, db: db, q: db, gens: map[int64]int{}, working: map[string]int{}, looked: map[int64]int64{}, moving: map[int64]string{}, filling: map[int64]string{}, broke: map[int64]map[string][]string{}, ups: map[int64]*Upload{}, news: make(chan string, 256)}
	s.wait.now, s.wait.errs, s.wait.made = map[string]progress{}, map[string]string{}, map[string]Waiting{}
	if err := s.load(); err != nil {
		db.Close()
		return nil, fmt.Errorf("the list of files can't be opened: %w", err)
	}
	if err := s.clearSpool(); err != nil {
		db.Close()
		return nil, fmt.Errorf("the folder for files on their way can't be used: %w", err)
	}
	s.ctx, s.end = context.WithCancel(context.Background())
	s.wg.Add(2)
	ch := f.Changes(s.ctx)
	go func() { // read on at once: whoever sends doesn't wait for us
		defer s.wg.Done()
		for {
			select {
			case <-s.ctx.Done():
				return
			case p, ok := <-ch:
				if !ok {
					return
				}
				select {
				case s.news <- p:
				case <-s.ctx.Done():
					return
				}
			}
		}
	}()
	go s.follow()
	return s, nil
}

// ID is another one after the list of files was lost: identifiers from before mean nothing then.
func (s *Store) ID() string { return s.epoch }

// Close stops the store. What the system still holds back it hands over the next time.
func (s *Store) Close() {
	s.end()
	s.wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db.Close()
}

// ---------- names ----------

// fold is equal for two names that can't be in one folder of a Mac.
func fold(n string) string { return norm.NFC.String(cases.Fold().String(norm.NFD.String(n))) }

func join(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

func depth(p string) int {
	if p == "" {
		return 0
	}
	return strings.Count(p, "/") + 1
}

func deviceOf(p string) string { d, _, _ := strings.Cut(p, "/"); return d }

// numbered is "report (2).docx".
func numbered(name string, n int) string {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" || len(ext) > 20 {
		stem, ext = name, ""
	}
	return fmt.Sprintf("%s (%d)%s", stem, n, ext)
}

func version(v drive.Version) string { return fmt.Sprintf("%d.%d", v.Size, v.Mtime) }

func parseVersion(s string) (v drive.Version, ok bool) {
	a, b, ok := strings.Cut(s, ".")
	var e1, e2 error
	v.Size, e1 = strconv.ParseInt(a, 10, 64)
	v.Mtime, e2 = strconv.ParseInt(b, 10, 64)
	return v, ok && e1 == nil && e2 == nil
}

func idText(id int64) string {
	if id == rootID {
		return Root
	}
	return strconv.FormatInt(id, 10)
}

func parseID(s string) (int64, bool) {
	if s == Root {
		return rootID, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > rootID
}

// ---------- looking ----------

// Item is what is known of one item.
func (s *Store) Item(id string) (Item, error) {
	n, ok := parseID(id)
	if !ok {
		return Item{}, drive.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.get(n)
	if err != nil {
		return Item{}, err
	}
	return s.item(r)
}

// Children is a page of what is in a folder: up to limit items after the identifier after,
// and where the next page begins, "" for the end. The first page asks the owner. A folder
// that was looked at before is shown as it was while its device is away.
func (s *Store) Children(ctx context.Context, id, after string, limit int) ([]Item, string, error) {
	n, ok := parseID(id)
	if !ok {
		return nil, "", drive.ErrNotExist
	}
	if after == "" {
		s.mu.Lock()
		r, err := s.get(n)
		s.mu.Unlock()
		if err != nil {
			return nil, "", err
		}
		if !r.dir {
			return nil, "", drive.ErrNotDir
		}
		if err := s.look(ctx, n); err != nil && (r.listed == 0 || errors.Is(err, drive.ErrNotExist) || errors.Is(err, ErrDenied)) {
			return nil, "", err
		}
	}
	from, _ := strconv.ParseInt(after, 10, 64)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.page(true, `parent=? AND gone=0 AND id>? ORDER BY id LIMIT ?`, limit, n, from)
}

// All is a page of everything that is known, folders before what is in them.
func (s *Store) All(after string, limit int) ([]Item, string, error) {
	from, _ := strconv.ParseInt(after, 10, 64)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.page(false, `gone=0 AND id>1 AND id>? ORDER BY id LIMIT ?`, limit, from)
}

func (s *Store) page(inside bool, where string, limit int, args ...any) ([]Item, string, error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	rs, err := s.rows(where, append(args, limit)...)
	if err != nil {
		return nil, "", err
	}
	out, err := s.items(rs, inside)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rs) == limit {
		next = strconv.FormatInt(rs[len(rs)-1].id, 10)
	}
	return out, next, nil
}

// Anchor stands for everything that is known now.
func (s *Store) Anchor() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.anchor(s.seq)
}

func (s *Store) anchor(seq int64) string { return s.epoch + "." + strconv.FormatInt(seq, 10) }

// Changes is what is different since anchor: items as they are now, the identifiers of
// those that are gone, a new anchor, and whether there is more behind it.
func (s *Store) Changes(anchor string, limit int) (items []Item, gone []string, next string, more bool, err error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	epoch, num, _ := strings.Cut(anchor, ".")
	from, perr := strconv.ParseInt(num, 10, 64)
	s.mu.Lock()
	defer s.mu.Unlock()
	if perr != nil || epoch != s.epoch || from > s.seq || from < s.floor() {
		return nil, nil, "", false, ErrExpired
	}
	rs, err := s.rows(`seq>? AND id>1 ORDER BY seq LIMIT ?`, from, limit)
	if err != nil {
		return nil, nil, "", false, err
	}
	items, gone, next = []Item{}, []string{}, s.anchor(from)
	for _, r := range rs {
		next = s.anchor(r.seq)
		s.told = max(s.told, r.seq)
		if r.gone {
			gone = append(gone, idText(r.id))
			continue
		}
		i, err := s.items([]row{r}, false)
		if err != nil {
			return nil, nil, "", false, err
		}
		items = append(items, i...)
	}
	return items, gone, next, len(rs) == limit, nil
}

// Path is where an item is, for people and for tests.
func (s *Store) Path(id string) (string, error) {
	n, ok := parseID(id)
	if !ok {
		return "", drive.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path(n)
}

// ---------- following ----------

const (
	gather  = 300 * time.Millisecond // a move is two changes, and they come one after the other
	lookFor = 30 * time.Second
	again   = time.Minute // for folders that couldn't be looked at
)

// follow looks again at the folders that changed, if the system knows them.
func (s *Store) follow() {
	defer s.wg.Done()
	retry := time.NewTicker(again)
	defer retry.Stop()
	for {
		dirs := map[string]bool{}
		select {
		case <-s.ctx.Done():
			return
		case p := <-s.news:
			dirs[p] = true
		case <-retry.C:
			s.lookAt(s.stale(""))
			continue
		}
		for wait := time.After(gather); wait != nil; {
			select {
			case <-s.ctx.Done():
				return
			case p := <-s.news:
				dirs[p] = true
			case <-wait:
				wait = nil
			}
		}
		var ids []int64
		for p := range dirs {
			dev, cameOrWent := strings.CutSuffix(p, "/")
			switch {
			case cameOrWent:
				if on, _ := s.fs.Online(dev); on {
					ids = append(ids, s.stale(dev)...)
					s.opt.Back(dev)
				}
			case p == "":
				ids = append(ids, rootID)
			case depth(p) == 1:
				ids = append(ids, s.markBelow(p)...)
			default:
				if id := s.markPath(p); id != 0 {
					ids = append(ids, id)
				}
			}
		}
		s.lookAt(ids)
		if s.opt.Trace {
			s.opt.Log("files: %d changed, %d of them known, now at %s", len(dirs), len(ids), s.Anchor())
		}
	}
}

// lookAt looks at folders together, so that what left one and came to another is seen as
// moved. Many are taken in parts.
func (s *Store) lookAt(ids []int64) {
	const most = 64
	for len(ids) > 0 && s.ctx.Err() == nil {
		part := ids[:min(most, len(ids))]
		ids = ids[len(part):]
		ctx, cancel := context.WithTimeout(s.ctx, lookFor)
		if err := s.look(ctx, part...); err != nil && s.ctx.Err() == nil && !errors.Is(err, drive.ErrOffline) {
			s.opt.Log("files: a folder couldn't be looked at again: %v", drive.Why(err))
		}
		cancel()
	}
}

// Find is the item with a name in a folder, after asking the owner what is there.
func (s *Store) Find(ctx context.Context, parent, name string) (Item, error) {
	n, ok := parseID(parent)
	if !ok {
		return Item{}, ErrNoParent
	}
	if err := s.look(ctx, n); errors.Is(err, drive.ErrNotExist) {
		return Item{}, ErrNoParent
	} else if err != nil {
		return Item{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, err := s.rows(`parent=? AND gone=0`, n)
	if err != nil {
		return Item{}, err
	}
	want := fold(name)
	for _, r := range rs {
		if fold(r.shown) == want {
			return s.item(r)
		}
	}
	return Item{}, drive.ErrNotExist
}

// SetExtra keeps something with an item that its owner has no place for.
func (s *Store) SetExtra(id, extra string) (Item, error) {
	n, ok := parseID(id)
	if !ok || n == rootID {
		return Item{}, drive.ErrFixed
	}
	if len(extra) > 128<<10 {
		extra = ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.get(n)
	if err != nil {
		return Item{}, err
	}
	if r.extra != extra {
		r.extra, r.seq = extra, s.next()
		if err := r.save(s.db); err != nil {
			return Item{}, err
		}
		go s.opt.Changed()
	}
	return s.item(r)
}
