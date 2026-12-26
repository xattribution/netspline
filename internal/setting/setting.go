// Package setting reads the settings that come from the environment. They are called
// NETSPLINE_…; the BURROW_… they were called before go on working, and the new one counts
// when both are there.
package setting

import (
	"os"
	"regexp"
	"strings"

	"netspline/internal/kept"
)

const prefix = "NETSPLINE_"

// Get is the value of NETSPLINE_X, or of BURROW_X where that has none.
func Get(name string) string { return From(os.Getenv)(name) }

// From is Get for an environment that comes from elsewhere.
func From(env func(string) string) func(string) string {
	return func(name string) string {
		if v := strings.TrimSpace(env(name)); v != "" {
			return v
		}
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			return strings.TrimSpace(env(kept.Setting + rest))
		}
		return ""
	}
}

var names = regexp.MustCompile(prefix + `[A-Z_]*[A-Z]`)

// Words is a message about settings with the names the person has in their file, so they
// find the line it is about.
func Words(text string) string { return WordsFrom(text, os.Getenv) }

// WordsFrom is Words for an environment that comes from elsewhere.
func WordsFrom(text string, env func(string) string) string {
	return names.ReplaceAllStringFunc(text, func(n string) string {
		if old := kept.Setting + n[len(prefix):]; strings.TrimSpace(env(n)) == "" && strings.TrimSpace(env(old)) != "" {
			return old
		}
		return n
	})
}
