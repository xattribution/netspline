//go:build race

package picture

// slow: the race detector makes the same work take ten times as long.
const slow = true
