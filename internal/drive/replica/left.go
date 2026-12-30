package replica

import (
	"io/fs"
	"os"
	"path/filepath"

	"netspline/internal/drive"
)

// Sort goes through the folder that is left of a location that was taken away. The system
// leaves all it had a copy of when something in it wasn't sent. What is as its owner has it
// is deleted here, so that only the rest stays, and whether there is any is returned.
func (s *Store) Sort(dir string) (unsent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var dirs []string
	known := map[string]int64{".": rootID}
	_ = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			unsent = true // it can't be looked at, so it is said to be there
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		var r row
		if up, ok := known[filepath.Dir(rel)]; ok && rel != "." {
			if rs, err := s.rows(`parent=? AND gone=0`, up); err == nil {
				want := fold(e.Name())
				for _, x := range rs {
					if fold(x.shown) == want {
						r = x
					}
				}
			}
		}
		if e.IsDir() {
			unlock(p)
			dirs = append(dirs, p)
			if r.id != 0 && r.dir {
				known[rel] = r.id
			}
			return nil
		}
		fi, err := e.Info()
		same := err == nil && fi.Mode().IsRegular() && r.id != 0 && !r.dir && fi.Size() == r.size && abs(fi.ModTime().UnixMilli()-r.mtime) <= 1
		if same || drive.JunkName(e.Name()) {
			unlock(p)
			if os.Remove(p) == nil {
				return nil
			}
		}
		unsent = true
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i]) // only when it is empty
	}
	return unsent
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
