//go:build race

package replica

import "time"

const soon = time.Minute // the race detector makes the database about ten times slower
