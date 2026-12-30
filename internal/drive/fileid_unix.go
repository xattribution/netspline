//go:build !windows

package drive

import (
	"io/fs"
	"strconv"
	"syscall"
)

// FileID is what the disk calls a file or folder, which stays when it is moved, or "" where
// a disk doesn't say. After it is deleted something else can get the same.
func FileID(fi fs.FileInfo) string {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Ino != 0 {
		return strconv.FormatUint(uint64(st.Dev), 36) + "-" + strconv.FormatUint(uint64(st.Ino), 36)
	}
	return ""
}
