package drive

import "io/fs"

// FileID is "" on Windows: to ask for it every file would have to be opened.
func FileID(fs.FileInfo) string { return "" }
