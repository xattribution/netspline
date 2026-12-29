//go:build race

package paper

// slow: the race detector makes the same work take ten times as long.
const slow = true
