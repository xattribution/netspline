package replica

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"slices"

	"netspline/internal/drive"
)

// Packages. A document of Pages or an app is a folder that Finder shows as one file. When one
// is made in the location, the system hands it over as a whole, and it wants to fetch it as a
// whole from then on. So for it the folder has a version like a file, made of all that is in
// it, and nothing is said about its content. The rows below it are there as for any folder,
// for the extension, which writes and reads it file by file. A folder with such a name that
// was made on another device stays a folder with files in it: that works as well.

// Seal makes a folder a package, or looks at one again: at all that is in it.
func (s *Store) Seal(ctx context.Context, id string) (Item, error) {
	n, ok := parseID(id)
	if !ok || n == rootID {
		return Item{}, drive.ErrFixed
	}
	for todo := []int64{n}; len(todo) > 0; {
		if err := s.look(ctx, todo...); err != nil {
			return Item{}, err
		}
		s.mu.Lock()
		var next []int64
		for _, d := range todo {
			rs, err := s.rows(`parent=? AND dir=1 AND gone=0`, d)
			if err != nil {
				s.mu.Unlock()
				return Item{}, err
			}
			for _, r := range rs {
				next = append(next, r.id)
			}
		}
		s.mu.Unlock()
		todo = next
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.get(n)
	if err != nil {
		return Item{}, err
	}
	if !r.pkg {
		r.pkg = true
		if err := r.save(s.db); err != nil {
			return Item{}, err
		}
	}
	if err := s.weigh(s.db, n); err != nil {
		return Item{}, err
	}
	if r, err = s.get(n); err != nil {
		return Item{}, err
	}
	return s.item(r)
}

// weigh works out the version of a package from its rows. s.mu is held.
func (s *Store) weigh(tx querier, id int64) error {
	tree, size, err := s.state(tx, id)
	if err != nil {
		return err
	}
	r, err := s.any(id)
	if err != nil || r.tree == tree && r.size == size {
		return err
	}
	r.tree, r.size, r.seq = tree, size, s.next()
	return r.save(tx)
}

func (s *Store) state(tx querier, id int64) (tree string, size int64, err error) {
	h := sha256.New()
	size, err = s.sum(tx, h, id, "")
	return "p" + hex.EncodeToString(h.Sum(nil))[:40], size, err
}

func (s *Store) sum(tx querier, h hash.Hash, id int64, at string) (size int64, err error) {
	rs, err := find(tx, `parent=? AND gone=0 ORDER BY name`, id)
	if err != nil {
		return 0, err
	}
	for _, r := range rs {
		p := join(at, r.name)
		if r.dir {
			fmt.Fprintf(h, "%q/\n", p)
			n, err := s.sum(tx, h, r.id, p)
			if err != nil {
				return 0, err
			}
			size += n
			continue
		}
		fmt.Fprintf(h, "%q %d %d\n", p, r.size, r.mtime)
		size += r.size
	}
	return size, nil
}

// packages gives those in which something changed since was a new version.
func (s *Store) packages(tx querier, was int64) error {
	rs, err := find(tx, `seq>?`, was)
	if err != nil {
		return err
	}
	seen, touched := map[int64]bool{}, map[int64]bool{}
	for _, r := range rs {
		for id := r.parent; id > rootID && !seen[id]; {
			seen[id] = true
			up, err := s.any(id)
			if err != nil {
				break
			}
			if up.pkg && !up.gone && s.filling[id] == "" {
				touched[id] = true
			}
			id = up.parent
		}
	}
	for id := range touched {
		if err := s.weigh(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// Make makes the folder for a new package. Unlike a folder it never is one that is there
// already, unless an earlier try to make this one broke off.
func (s *Store) Make(ctx context.Context, parent, name string) (Item, error) {
	name, err := newName(name)
	if err != nil {
		return Item{}, err
	}
	dir, dp, err := s.into(parent)
	if err != nil {
		return Item{}, err
	}
	for k := 0; k < 100; k++ {
		as := name
		if k > 0 {
			as = drive.ConflictName(name, s.opt.DeviceName, k)
		}
		p := join(dp, as)
		s.mu.Lock()
		if r, ok := s.at(p); ok && s.filling[r.id] == "new" {
			defer s.mu.Unlock()
			return s.item(r)
		}
		s.mu.Unlock()
		end := s.begin(p)
		m, err := limited(s, ctx, p, opLimit, opLimit, func(ctx context.Context) (drive.Info, error) { return s.fs.Mkdir(ctx, p) })
		var i Item
		if err == nil {
			m.Name, m.Dir, m.Size = as, true, 0
			if i, err = s.put(0, dir, m); err == nil {
				n, _ := parseID(i.ID)
				s.mu.Lock()
				s.note(s.filling, "fill", n, "new") // and the system isn't told before all of it is there
				_, err = s.db.Exec(`UPDATE items SET pkg=1 WHERE id=?`, n)
				s.mu.Unlock()
			}
		}
		end()
		if !errors.Is(err, drive.ErrExist) {
			if err != nil {
				err = s.lostParent(ctx, dir, err)
			}
			return i, err
		}
	}
	return Item{}, drive.ErrExist
}

// Fill begins to write a new content of a package that had the version base. If somebody else
// changed it, into is a new folder next to it, for the content from here.
func (s *Store) Fill(ctx context.Context, id, base string) (into Item, other bool, err error) {
	n, ok := parseID(id)
	if !ok {
		return Item{}, false, drive.ErrNotExist
	}
	s.mu.Lock()
	again := s.filling[n] == base && base != "" // the last try broke off, and what is different is ours
	s.mu.Unlock()
	i, err := s.Seal(ctx, id)
	if err != nil {
		return Item{}, false, err
	}
	s.mu.Lock()
	if was, ok := s.broke[n]; ok && again {
		now := map[string][]string{}
		err = s.inside(n, "", now)
		for p, v := range now {
			again = again && slices.Contains(was[p], v[0]) // or someone else was there too
		}
	}
	s.mu.Unlock()
	if err != nil {
		return Item{}, false, err
	}
	if again || i.Version == base {
		s.mu.Lock()
		s.note(s.filling, "fill", n, base)
		delete(s.broke, n)
		s.mu.Unlock()
		return i, false, nil
	}
	into, err = s.Make(ctx, i.Parent, i.Name) // that name is taken, so it gets another
	return into, true, err
}

// Filled ends what Fill began.
func (s *Store) Filled(ctx context.Context, id string) (Item, error) {
	i, err := s.Seal(ctx, id)
	if n, ok := parseID(id); ok && err == nil {
		s.mu.Lock()
		s.note(s.filling, "fill", n, "")
		delete(s.broke, n)
		s.mu.Unlock()
	}
	return i, err
}
