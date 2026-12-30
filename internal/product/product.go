// Package product has the name of the program, as it is on every screen, in file names and in
// links. docs/DESIGN.md, section 19, lists what else has it. What still has the name from
// before is in internal/kept.
package product

import _ "embed"

// Licenses are those of the software inside this program. ci/licenses.sh writes the file.
//
//go:embed licenses.txt
var Licenses string

const (
	Name    = "Netspline"
	ID      = "netspline" // the same for file names and links: lowercase letters only
	Connect = Name + " Connect"
	Links   = ID + "://" // links that open the app

	// Source is where the code of this program is. The license asks for a link to it wherever people
	// use the program over a network, so whoever changes the program links to their own.
	Source = "https://github.com/xattribution/netspline"
)
