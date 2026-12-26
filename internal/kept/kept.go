// Package kept is what still has the name Netspline had first, Burrow. All of it is agreed on
// with somebody: other devices and older versions, browsers, files in people's folders, or
// what a server has stored. A new name here would lock them out, so none of these change.
// Kept.kt in android/shared has the phone's half.
package kept

import (
	"net/http"
	"strings"
)

// What both sides of a connection put into keys, signatures and requests. A device with an
// older version and one with this one have to say the same.
const (
	Channel = "burrow-v1 "         // starts every label of a key in the channel between devices
	Account = "burrow-account-v1 " // the same for an account: its list of devices, signatures and codes
	Scheme  = "Burrow "            // how a device's Authorization header to a Connect server begins
	Tunnel  = "burrow-tunnel/1"    // the protocol a device asks for when it holds its line open
	Direct  = "burrow-direct/1 "   // the same for a direct connection
	Host    = "burrow"             // who a request is for that came through a Connect server. Certificates name it too, for proxies that check it
	Alive   = "burrow app"         // what an app that is running answers when another one starts
	Pair    = "burrow://pair?"     // the link in a pairing code, which the phone app opens

	// Header is what a page or a script sends with a change, as X-Netspline is now. Other
	// servers are always asked with this one, which every version knows. The rest begin with
	// it: -Code, -Code-State, -Relay and -Session of a code for sending, -Nonce and -Proof
	// between two starts of the app.
	Header = "X-Burrow"
)

// What is stored.
const (
	Database = "burrow.db" // a server's or computer's database, if it was set up with 0.1.4 or before
	Cert     = "burrow"    // the same for state/tls/burrow.crt and .key, which proxies have a copy of
	Cookie   = "burrow_"   // starts the names of cookies: with other ones, everyone would be signed out
	Remotes  = "burrow-remote"
	Remote   = "burrow"         // the kind of a connected server, in the database and in calls
	Stripe   = "burrow_account" // which account a subscription at Stripe belongs to
	Setting  = "BURROW_"        // starts the settings in people's compose files. See internal/setting

	// Hidden starts the names of uploads in progress and of the trash, in people's folders.
	// They are still made with it: an older version that looks at the same folder, or that
	// someone goes back to, hides these names and no others.
	Hidden = ".burrow-"
)

// Page reports whether a request has the header that a page on another site can't send,
// under either name.
func Page(h http.Header) bool { return h.Get("X-Netspline") == "1" || h.Get(Header) == "1" }

// IsHidden reports whether a name is one of this program's own files in someone's folder.
// Names with today's name count as well, so that they can be made one day.
func IsHidden(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, Hidden) || strings.HasPrefix(name, ".netspline-")
}
