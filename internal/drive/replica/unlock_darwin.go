package replica

import (
	"os"

	"golang.org/x/sys/unix"
)

// unlock takes away what keeps a person from deleting something: the system locks what
// couldn't be changed in the location.
func unlock(p string) {
	_ = unix.Chflags(p, 0)
	if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
		_ = os.Chmod(p, 0o700)
	}
}
