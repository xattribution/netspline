//go:build !race

package replica

import "time"

const soon = 10 * time.Second // a folder with 5000 files
