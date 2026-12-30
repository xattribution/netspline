package replica

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"netspline/internal/drive"
)

// seen is what the owner says is in a folder.
type seen struct {
	id     int64
	path   string
	gen    int
	ticket int64
	list   []drive.Info
	keys   map[string]string // of devices, by name
}

// look asks the owners what is in folders now and writes down what is different. Several
// are written down together, so that what left one and came to another keeps its identifier.
func (s *Store) look(ctx context.Context, ids ...int64) error {
	var first error
	for try := 0; len(ids) > 0 && try < 6; try++ {
		got, absent, err := s.ask(ctx, ids)
		first = errOr(first, err)
		if more := s.elsewhere(got); len(more) > 0 { // something here may have come from there
			extra, _, _ := s.ask(ctx, more)
			got = append(got, extra...)
		}
		if more := s.nearby(got); len(more) > 0 { // and what is gone here may be there now
			extra, _, _ := s.ask(ctx, more)
			got = append(got, extra...)
		}
		redo, err := s.write(got)
		if err != nil {
			return err
		}
		if len(absent) > 0 {
			moved, err := s.missing(ctx, ids, absent)
			first = errOr(first, err)
			redo = append(redo, moved...)
		}
		ids = redo
	}
	return first
}

// list is what an owner says is in a folder, without what has no place here. Names come from
// other devices, so one that can't be a name, or comes twice, isn't believed: a "../x" would be
// written outside of its folder. odd counts those. What systems leave everywhere is left out
// too, because this system makes its own.
func (s *Store) list(ctx context.Context, p string) (l []drive.Info, odd int, err error) {
	all, err := s.fs.List(ctx, p)
	have := make(map[string]bool, len(all))
	for _, i := range all {
		switch {
		case !drive.GoodName(i.Name) || have[i.Name]:
			odd++
		case !drive.JunkName(i.Name):
			have[i.Name] = true
			l = append(l, i)
		}
	}
	return l, odd, err
}

// ask lists folders, a few at a time. Those that aren't where they were are in absent, with
// that place. One that can't be listed for another reason is left out, and the first such
// reason is returned.
func (s *Store) ask(ctx context.Context, ids []int64) (got []seen, absent map[int64]string, first error) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	absent = map[int64]string{}
	slots := make(chan struct{}, 8)
	asked := map[int64]bool{} // a folder that is written down twice at once has all that is new twice
	for _, id := range ids {
		if asked[id] {
			continue
		}
		asked[id] = true
		s.mu.Lock()
		r, err := s.get(id)
		p := ""
		if err == nil {
			p, err = s.path(id)
		}
		s.ticket++
		w := seen{id: id, path: p, gen: s.gens[id], ticket: s.ticket}
		s.mu.Unlock()
		if err == nil && !r.dir {
			err = drive.ErrNotDir
		}
		if err != nil {
			mu.Lock()
			first = errOr(first, err)
			mu.Unlock()
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			l, _, err := s.list(ctx, p)
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, drive.ErrNotExist) && p != "" {
				absent[id] = p
				return
			}
			if err != nil {
				first = errOr(first, err)
				return
			}
			w.list = l
			if k, ok := s.fs.(Keyer); ok && p == "" {
				w.keys = map[string]string{}
				for _, i := range l {
					w.keys[i.Name] = k.Key(i.Name)
				}
			}
			got = append(got, w)
		}()
	}
	wg.Wait()
	return got, absent, first
}

// missing finds out about folders that couldn't be listed because they aren't there. The
// folders they were in say whether they are gone, or moved and have to be asked for again.
func (s *Store) missing(ctx context.Context, asked []int64, absent map[int64]string) (moved []int64, err error) {
	above := map[int64]bool{}
	s.mu.Lock()
	for id := range absent {
		if r, err := s.get(id); err == nil && !slices.Contains(asked, r.parent) {
			above[r.parent] = true
		}
	}
	s.mu.Unlock()
	if len(above) > 0 {
		if err := s.look(ctx, slices.Collect(maps.Keys(above))...); err != nil && !errors.Is(err, drive.ErrNotExist) {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, was := range absent {
		p, gerr := s.path(id)
		if _, e := s.get(id); e != nil || gerr != nil {
			err = errOr(err, drive.ErrNotExist)
		} else if p != was {
			moved = append(moved, id)
		} else {
			err = errOr(err, ErrDenied)
		}
	}
	return moved, err
}

func errOr(first, err error) error {
	if first != nil {
		return first
	}
	return err
}

// fidOf makes what an owner's disk calls a file unique among all devices.
func fidOf(device int64, i drive.Info) string {
	if i.ID == "" || device == 0 {
		return ""
	}
	return strconv.FormatInt(device, 10) + ":" + i.ID
}

// deviceRow is the device an item is on. s.mu is held.
func (s *Store) deviceRow(id int64) int64 {
	for id != rootID {
		r, err := s.any(id)
		if err != nil {
			return 0
		}
		if r.parent == rootID {
			return id
		}
		id = r.parent
	}
	return 0
}

// same reports whether a file that disappeared can be the one that appeared. A disk gives
// the number of a file that was deleted to a new one, so that alone doesn't say it.
func same(r row, i drive.Info) bool {
	return r.dir == i.Dir && (r.dir || r.size == i.Size && r.mtime == i.Mtime)
}

// elsewhere is the folders something new in got was in before, as far as known.
func (s *Store) elsewhere(got []seen) (more []int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	have := map[int64]bool{}
	for _, w := range got {
		have[w.id] = true
	}
	for _, w := range got {
		dev := s.deviceRow(w.id)
		if dev == 0 {
			continue
		}
		rs, err := s.rows(`parent=? AND gone=0`, w.id)
		if err != nil {
			return nil
		}
		names := map[string]bool{}
		for _, r := range rs {
			names[r.name] = true
		}
		fresh := map[string]drive.Info{}
		for _, i := range w.list {
			if fid := fidOf(dev, i); fid != "" && !names[i.Name] {
				fresh[fid] = i
			}
		}
		for some := range slices.Chunk(slices.Collect(maps.Keys(fresh)), 500) {
			args := make([]any, len(some))
			for n, f := range some {
				args[n] = f
			}
			rs, _ := s.rows(`gone=0 AND fid IN (?`+strings.Repeat(",?", len(some)-1)+`)`, args...)
			for _, r := range rs {
				if same(r, fresh[r.fid]) && !have[r.parent] && len(more) < 32 {
					have[r.parent] = true
					more = append(more, r.parent)
				}
			}
		}
	}
	return more
}

// nearby is the folders around those from which something disappeared: most things that are
// moved don't go far. What went further is a new item where it turns up.
func (s *Store) nearby(got []seen) (more []int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	have, fids := map[int64]bool{}, map[string]bool{}
	for _, w := range got {
		have[w.id] = true
		dev := s.deviceRow(w.id)
		for _, i := range w.list {
			fids[fidOf(dev, i)] = true
		}
	}
	for _, w := range got {
		names := map[string]bool{}
		for _, i := range w.list {
			names[i.Name] = true
		}
		rs, err := s.rows(`parent=? AND gone=0`, w.id)
		if err != nil {
			return nil
		}
		if !slices.ContainsFunc(rs, func(r row) bool { return r.fid != "" && !names[r.name] && !fids[r.fid] }) {
			continue
		}
		around, _ := s.rows(`gone=0 AND dir=1 AND listed>0 AND (parent=?1 OR id=(SELECT parent FROM items WHERE id=?1)) ORDER BY listed DESC LIMIT 16`, w.id)
		for _, r := range around {
			if r.id != rootID && !have[r.id] {
				have[r.id] = true
				more = append(more, r.id)
			}
		}
	}
	return more
}

// write notes what is different from what is known, and returns folders that have to be
// asked for again because something in them was changed from here in the meantime.
func (s *Store) write(got []seen) (redo []int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err = s.change(func(tx *sql.Tx) error {
		type arrival struct {
			w   *seen
			dev int64
			i   drive.Info
		}
		var came []arrival
		var names []int64
		left := map[int64]row{} // what isn't where it was
		fids := map[string]int64{}
		for n := range got {
			w := &got[n]
			if s.gens[w.id] != w.gen {
				redo = append(redo, w.id)
				continue
			}
			if s.looked[w.id] > w.ticket {
				continue // someone asked later and was faster
			}
			f, err := find(tx, `id=? AND gone=0`, w.id)
			if err != nil {
				return err
			}
			if len(f) == 0 {
				continue
			}
			rs, err := find(tx, `parent=? AND gone=0`, w.id)
			if err != nil {
				return err
			}
			names = append(names, w.id)
			known := map[string]row{}
			for _, r := range rs {
				if s.working[join(w.path, r.name)] > 0 {
					continue
				}
				if _, twice := known[r.name]; twice {
					if err := s.drop(tx, r); err != nil {
						return err
					}
					continue
				}
				known[r.name] = r
			}
			dev := s.deviceRow(w.id)
			if w.keys != nil {
				rekey(known, w.keys)
			}
			for _, i := range w.list {
				if s.working[join(w.path, i.Name)] > 0 {
					continue
				}
				r, ok := known[i.Name]
				if !ok || r.dir != i.Dir {
					came = append(came, arrival{w, dev, i})
					continue
				}
				delete(known, i.Name)
				if err := s.update(tx, r, i, fidOf(dev, i), w.keys[i.Name]); err != nil {
					return err
				}
			}
			s.looked[w.id] = w.ticket
			for _, r := range known {
				left[r.id] = r
				if r.fid != "" {
					fids[r.fid] = r.id
				}
			}
			if _, err := tx.Exec(`UPDATE items SET listed=?,stale=0 WHERE id=?`, stamp(), w.id); err != nil {
				return err
			}
		}
		untold := map[string]row{} // gone since the last time, and the system hasn't heard of that yet
		if len(came) > 0 {
			ts, err := find(tx, `gone=1 AND fid<>'' AND seq>?`, s.told)
			if err != nil {
				return err
			}
			for _, r := range ts {
				untold[r.fid] = r
			}
		}
		for _, a := range came {
			fid := fidOf(a.dev, a.i)
			r := row{parent: a.w.id, name: a.i.Name, shown: a.i.Name, dir: a.i.Dir, size: a.i.Size, mtime: a.i.Mtime, ro: a.i.ReadOnly, fid: fid, key: a.w.keys[a.i.Name]}
			if old, ok := left[fids[fid]]; fid != "" && ok && same(old, a.i) {
				delete(left, old.id)
				r.id, r.listed, r.stale = old.id, old.listed, old.stale
			} else if old, ok := untold[fid]; fid != "" && ok && same(old, a.i) {
				delete(untold, fid)
				r.id = old.id
			}
			r.seq = s.next()
			if r.id == 0 {
				err = r.add(tx)
			} else {
				err = r.save(tx)
			}
			if err != nil {
				return err
			}
		}
		for _, r := range left {
			if err := s.drop(tx, r); err != nil {
				return err
			}
		}
		for _, id := range names {
			if err := s.names(tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	return redo, err
}

// rekey gives a device that has another name now the row it had.
func rekey(known map[string]row, keys map[string]string) {
	by := map[string]row{}
	for _, r := range known {
		if r.key != "" {
			by[r.key] = r
		}
	}
	for name, k := range keys {
		r, ok := by[k]
		if k == "" || !ok || r.name == name {
			continue
		}
		if o, ok := known[name]; ok && o.key == k {
			continue
		}
		if known[r.name].id == r.id {
			delete(known, r.name)
		}
		known[name] = r
	}
}

// update writes down what is different about an item that is still there.
func (s *Store) update(tx querier, r row, i drive.Info, fid, key string) error {
	if i.Dir {
		i.Size = 0
	}
	if r.name == i.Name && r.size == i.Size && r.mtime == i.Mtime && r.ro == i.ReadOnly {
		if r.fid != fid || r.key != key {
			r.fid, r.key = fid, key
			return r.save(tx)
		}
		return nil
	}
	r.name, r.size, r.mtime, r.ro, r.fid, r.key, r.seq = i.Name, i.Size, i.Mtime, i.ReadOnly, fid, key, s.next()
	return r.save(tx)
}

// names decides what everything in a folder is called on this computer. Two names that
// differ in case only, or in how an accent is written, can't both be in a folder of a Mac:
// the later one gets a number here, and keeps its name on its device.
func (s *Store) names(tx querier, dir int64) error {
	rs, err := find(tx, `parent=? AND gone=0 ORDER BY id`, dir)
	if err != nil {
		return err
	}
	folds := make([]string, len(rs))
	taken := make(map[string]bool, len(rs))
	for n, r := range rs {
		folds[n] = fold(r.name)
	}
	for n, r := range rs { // first those that can have their own name
		if !taken[folds[n]] {
			taken[folds[n]] = true
			folds[n] = ""
			if r.shown != r.name {
				if err := s.rename(tx, r, r.name); err != nil {
					return err
				}
			}
		}
	}
	for n, r := range rs {
		if folds[n] == "" {
			continue
		}
		for k := 2; ; k++ {
			as := numbered(r.name, k)
			if f := fold(as); !taken[f] {
				taken[f] = true
				if r.shown != as {
					if err := s.rename(tx, r, as); err != nil {
						return err
					}
				}
				break
			}
		}
	}
	return nil
}

func (s *Store) rename(tx querier, r row, as string) error {
	if r.shown == "" { // new, it has its number already
		_, err := tx.Exec(`UPDATE items SET shown=? WHERE id=?`, as, r.id)
		return err
	}
	_, err := tx.Exec(`UPDATE items SET shown=?,seq=? WHERE id=?`, as, s.next(), r.id)
	return err
}
