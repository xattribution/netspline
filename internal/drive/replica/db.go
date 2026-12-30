package replica

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"netspline/internal/drive"
)

// row is an item in the database.
type row struct {
	id, parent  int64
	name, shown string // on its device, and here, where two that differ in case can't both be
	dir         bool
	size, mtime int64
	ro          bool
	fid         string // what the owner's disk calls it: it stays when the file is moved
	key         string // of a device
	seq         int64  // the change that made it what it is
	gone        bool
	listed      int64 // when the owner last said what is in it, 0 for never
	stale       bool  // something in it changed since
	extra       string
	pkg         bool   // the system takes it as one file: see package.go
	tree        string // the version of a package
}

const columns = `id,parent,name,shown,dir,size,mtime,ro,fid,key,seq,gone,listed,stale,extra,pkg,tree`

func openDB(file string) (*sql.DB, error) {
	open := func() (*sql.DB, error) {
		db, err := sql.Open("sqlite", "file:"+file+"?_pragma=busy_timeout(2000)&_pragma=locking_mode(EXCLUSIVE)&_pragma=synchronous(NORMAL)&_pragma=journal_mode(WAL)")
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		for _, q := range []string{
			`CREATE TABLE IF NOT EXISTS about (k TEXT PRIMARY KEY, v TEXT NOT NULL) WITHOUT ROWID`,
			`CREATE TABLE IF NOT EXISTS items (id INTEGER PRIMARY KEY AUTOINCREMENT, parent INTEGER NOT NULL, name TEXT NOT NULL, shown TEXT NOT NULL,
				dir INTEGER NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL, ro INTEGER NOT NULL, fid TEXT NOT NULL, key TEXT NOT NULL,
				seq INTEGER NOT NULL, gone INTEGER NOT NULL, listed INTEGER NOT NULL, stale INTEGER NOT NULL, extra TEXT NOT NULL DEFAULT '', pkg INTEGER NOT NULL DEFAULT 0, tree TEXT NOT NULL DEFAULT '')`,
			`CREATE INDEX IF NOT EXISTS items_place ON items(parent,name) WHERE gone=0`,
			`CREATE INDEX IF NOT EXISTS items_seq ON items(seq)`,
			`CREATE INDEX IF NOT EXISTS items_fid ON items(fid) WHERE fid<>''`,
			`CREATE TABLE IF NOT EXISTS sending (path TEXT PRIMARY KEY, sum TEXT NOT NULL, note TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL, at INTEGER NOT NULL) WITHOUT ROWID`,
			`CREATE TABLE IF NOT EXISTS unfinished (kind TEXT NOT NULL, id INTEGER NOT NULL, what TEXT NOT NULL, PRIMARY KEY(kind,id)) WITHOUT ROWID`,
			`INSERT OR IGNORE INTO items(id,parent,name,shown,dir,size,mtime,ro,fid,key,seq,gone,listed,stale) VALUES(1,0,'','',1,0,0,1,'','',0,0,0,0)`,
		} {
			if _, err := db.Exec(q); err != nil {
				db.Close()
				return nil, err
			}
		}
		return db, nil
	}
	db, err := open()
	if err == nil || strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "BUSY") || errors.Is(err, os.ErrPermission) {
		return db, err
	}
	// Damaged. With a new one the system hears that its anchor is unknown, and is told
	// everything again.
	Forget(file)
	return open()
}

// Forget removes the database.
func Forget(file string) {
	for _, s := range []string{"", "-journal", "-wal", "-shm"} {
		_ = os.Remove(file + s)
	}
}

func (s *Store) load() error {
	err := s.db.QueryRow(`SELECT v FROM about WHERE k='epoch'`).Scan(&s.epoch)
	if errors.Is(err, sql.ErrNoRows) {
		var b [8]byte
		_, _ = rand.Read(b[:])
		s.epoch = hex.EncodeToString(b[:])
		_, err = s.db.Exec(`INSERT INTO about(k,v) VALUES('epoch',?)`, s.epoch)
	}
	if err != nil {
		return err
	}
	if err := s.db.QueryRow(`SELECT max(seq) FROM items`).Scan(&s.seq); err != nil {
		return err
	}
	s.seq = max(s.seq, s.floor()) // the last change may have been one that is forgotten
	s.told = s.seq
	if err := s.unfinished(); err != nil {
		return err
	}
	return s.forgetGone()
}

// unfinished reads what an earlier run was in the middle of.
func (s *Store) unfinished() error {
	rs, err := s.db.Query(`SELECT kind,id,what FROM unfinished`)
	if err != nil {
		return err
	}
	for rs.Next() {
		var kind, what string
		var id int64
		if err = rs.Scan(&kind, &id, &what); err != nil {
			break
		}
		if kind == "move" {
			s.moving[id] = what
		} else {
			s.filling[id] = what
		}
	}
	err = errOr(err, rs.Err())
	rs.Close() // there is only one connection
	for id, what := range s.filling {
		if err == nil && what != "new" {
			s.broke[id], err = s.asLeft(id)
		}
	}
	return err
}

// asLeft is the files of a package with their versions, as far as this end knows. What was being
// sent when the program ended can have arrived, or not.
func (s *Store) asLeft(id int64) (map[string][]string, error) {
	in := map[string][]string{}
	top, err := s.path(id)
	if err == nil {
		err = s.inside(id, "", in)
	}
	if err != nil {
		return nil, err
	}
	rs, err := s.db.Query(`SELECT path,size,mtime FROM sending`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	for rs.Next() {
		var p string
		var v drive.Version
		if err := rs.Scan(&p, &v.Size, &v.Mtime); err != nil {
			return nil, err
		}
		if p, ok := strings.CutPrefix(p, top+"/"); ok {
			in[p] = append(in[p], version(v))
		}
	}
	return in, rs.Err()
}

func (s *Store) inside(id int64, at string, in map[string][]string) error {
	rs, err := s.rows(`parent=? AND gone=0`, id)
	for _, r := range rs {
		p := join(at, r.name)
		if !r.dir {
			in[p] = append(in[p], version(drive.Version{Size: r.size, Mtime: r.mtime}))
		} else if err == nil {
			err = s.inside(r.id, p, in)
		}
	}
	return err
}

// note keeps in m, and through a restart, that something was begun with an item; "" ends that.
// s.mu is held.
func (s *Store) note(m map[int64]string, kind string, id int64, what string) {
	if what == "" {
		delete(m, id)
		_, _ = s.db.Exec(`DELETE FROM unfinished WHERE kind=? AND id=?`, kind, id)
		return
	}
	m[id] = what
	_, _ = s.db.Exec(`INSERT OR REPLACE INTO unfinished(kind,id,what) VALUES(?,?,?)`, kind, id, what)
}

const keepGone = 20000 // of what is gone, this many are remembered

// floor is the oldest change that can still be told.
func (s *Store) floor() (n int64) {
	_ = s.db.QueryRow(`SELECT v FROM about WHERE k='floor'`).Scan(&n)
	return n
}

func (s *Store) forgetGone() error {
	var at sql.NullInt64
	if err := s.db.QueryRow(`SELECT seq FROM items WHERE gone=1 ORDER BY seq DESC LIMIT 1 OFFSET ?`, keepGone).Scan(&at); errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM items WHERE gone=1 AND seq<=?`, at.Int64); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT OR REPLACE INTO about(k,v) VALUES('floor',?)`, at.Int64)
	return err
}

// What follows is called with s.mu held.

type querier interface {
	Query(string, ...any) (*sql.Rows, error)
	Exec(string, ...any) (sql.Result, error)
}

func find(q querier, where string, args ...any) ([]row, error) {
	rs, err := q.Query(`SELECT `+columns+` FROM items WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []row
	for rs.Next() {
		var r row
		if err := rs.Scan(&r.id, &r.parent, &r.name, &r.shown, &r.dir, &r.size, &r.mtime, &r.ro, &r.fid, &r.key, &r.seq, &r.gone, &r.listed, &r.stale, &r.extra, &r.pkg, &r.tree); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

func (s *Store) rows(where string, args ...any) ([]row, error) { return find(s.q, where, args...) }

func (s *Store) get(id int64) (row, error) {
	r, err := s.any(id)
	if err == nil && r.gone {
		err = drive.ErrNotExist
	}
	return r, err
}

func (s *Store) any(id int64) (row, error) {
	rs, err := s.rows(`id=?`, id)
	if err != nil {
		return row{}, err
	}
	if len(rs) == 0 {
		return row{}, drive.ErrNotExist
	}
	return rs[0], nil
}

// path is where an item is on its device, also one that is gone from a folder that is there.
func (s *Store) path(id int64) (string, error) {
	p := ""
	for first := true; id != rootID; first = false {
		r, err := s.any(id)
		if err != nil {
			return "", err
		}
		if r.gone && !first {
			return "", drive.ErrNotExist
		}
		if p = join(r.name, p); first {
			p = r.name
		}
		id = r.parent
	}
	return p, nil
}

// at finds a path that is known.
func (s *Store) at(p string) (row, bool) {
	r, err := s.any(rootID)
	if err != nil {
		return r, false
	}
	if p == "" {
		return r, true
	}
	for _, n := range strings.Split(p, "/") {
		rs, err := s.rows(`parent=? AND name=? AND gone=0`, r.id, n)
		if err != nil || len(rs) == 0 {
			return row{}, false
		}
		r = rs[0]
	}
	return r, true
}

func (s *Store) items(rs []row, inside bool) ([]Item, error) {
	out := make([]Item, 0, len(rs))
	above := map[int64]place{}
	for _, r := range rs {
		w, ok := above[r.parent]
		if !ok {
			var err error
			if w, err = s.placeOf(r.parent); errors.Is(err, drive.ErrNotExist) {
				continue // its folder is gone, and with it this
			} else if err != nil {
				return nil, err
			}
			above[r.parent] = w
		}
		if (w.in || r.pkg && r.tree == "") && !inside {
			continue // the system knows the package only
		}
		out = append(out, show(r, w))
	}
	return out, nil
}

func (s *Store) item(r row) (Item, error) {
	if r.id == rootID {
		return Item{ID: Root, Parent: Root, Dir: true, Fixed: true, ReadOnly: true, Meta: "1"}, nil
	}
	w, err := s.placeOf(r.parent)
	if err != nil {
		return Item{}, err
	}
	return show(r, w), nil
}

// place is what a folder means for what is in it.
type place struct {
	depth int
	ro    bool
	in    bool // of a package
}

func (s *Store) placeOf(id int64) (w place, err error) {
	for id != rootID {
		r, err := s.get(id)
		if err != nil {
			return w, err
		}
		w.depth++
		w.ro = w.ro || r.ro
		w.in = w.in || r.pkg
		id = r.parent
	}
	return w, nil
}

func show(r row, in place) Item {
	i := Item{ID: idText(r.id), Parent: idText(r.parent), Name: r.shown, Dir: r.dir, Mtime: r.mtime, ReadOnly: r.ro || in.ro || in.depth == 0, Fixed: in.depth < 2, Device: in.depth == 0, Extra: r.extra}
	if !r.dir {
		i.Size, i.Version = r.size, version(drive.Version{Size: r.size, Mtime: r.mtime})
	}
	if r.pkg {
		i.Package, i.Size, i.Version = true, r.size, r.tree
	}
	i.Meta = fmt.Sprintf("%s/%s/%d/%t%t", i.Parent, i.Name, i.Mtime, i.ReadOnly, i.Fixed)
	return i
}

func (r row) save(tx querier) error {
	_, err := tx.Exec(`UPDATE items SET parent=?,name=?,shown=?,dir=?,size=?,mtime=?,ro=?,fid=?,key=?,seq=?,gone=?,listed=?,stale=?,extra=?,pkg=?,tree=? WHERE id=?`,
		r.parent, r.name, r.shown, r.dir, r.size, r.mtime, r.ro, r.fid, r.key, r.seq, r.gone, r.listed, r.stale, r.extra, r.pkg, r.tree, r.id)
	return err
}

func (r *row) add(tx querier) error {
	res, err := tx.Exec(`INSERT INTO items(parent,name,shown,dir,size,mtime,ro,fid,key,seq,gone,listed,stale,extra) VALUES(?,?,?,?,?,?,?,?,?,?,0,0,0,?)`,
		r.parent, r.name, r.shown, r.dir, r.size, r.mtime, r.ro, r.fid, r.key, r.seq, r.extra)
	if err == nil {
		r.id, err = res.LastInsertId()
	}
	return err
}

// change runs f in one transaction and tells the system if anything got a new number.
func (s *Store) change(f func(tx *sql.Tx) error) error {
	was := s.seq
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	s.q = tx // the one connection is taken until it ends
	if err = f(tx); err == nil && s.seq != was {
		err = s.packages(tx, was)
	}
	s.q = s.db
	if err == nil {
		err = tx.Commit()
	} else {
		_ = tx.Rollback()
	}
	if err != nil {
		s.seq = was
		return err
	}
	if s.seq != was {
		go s.opt.Changed()
	}
	return nil
}

func (s *Store) next() int64 { s.seq++; return s.seq }

// drop marks an item as gone, with everything that is known to be in it.
func (s *Store) drop(tx querier, r row) error {
	in, err := find(tx, `id<>?1 AND gone=0 AND id IN (WITH RECURSIVE below(id) AS (SELECT ?1 UNION SELECT items.id FROM items JOIN below ON items.parent=below.id WHERE items.gone=0) SELECT id FROM below) ORDER BY id DESC`, r.id)
	if err != nil {
		return err
	}
	for _, x := range append(in, r) { // what is in a folder before the folder
		if _, err := tx.Exec(`UPDATE items SET gone=1,listed=0,stale=0,seq=? WHERE id=?`, s.next(), x.id); err != nil {
			return err
		}
	}
	return nil
}

// markPath and markBelow note that folders have to be looked at again, and return those the
// system knows the content of.
func (s *Store) markPath(p string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.at(p)
	if !ok || !r.dir || r.listed == 0 {
		return 0
	}
	_, _ = s.db.Exec(`UPDATE items SET stale=1 WHERE id=?`, r.id)
	return r.id
}

const below = `WITH RECURSIVE below(id) AS (SELECT ?1 UNION SELECT items.id FROM items JOIN below ON items.parent=below.id WHERE items.dir=1 AND items.gone=0) `

func (s *Store) markBelow(device string) []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.at(device)
	if !ok {
		return nil
	}
	_, _ = s.db.Exec(below+`UPDATE items SET stale=1 WHERE listed>0 AND id IN below`, r.id)
	return s.staleBelow(r.id)
}

// stale is the folders on a device, or on all, that couldn't be looked at when they changed.
func (s *Store) stale(device string) []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.at(device)
	if !ok {
		return nil
	}
	return s.staleBelow(r.id)
}

func (s *Store) staleBelow(id int64) (out []int64) {
	rs, err := s.db.Query(below+`SELECT id FROM items WHERE stale=1 AND gone=0 AND id IN below ORDER BY id`, id)
	if err != nil {
		return nil
	}
	defer rs.Close()
	for rs.Next() {
		var n int64
		if rs.Scan(&n) == nil {
			out = append(out, n)
		}
	}
	return out
}

func stamp() int64 { return time.Now().Unix() }
