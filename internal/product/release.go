package product

// The published apps that a server offers for download. NETSPLINE_CONNECT_DOWNLOADS_FILE
// replaces them. A new release changes this file and nothing else.
const (
	Version  = "0.1.7"
	releases = "https://github.com/xattribution/netspline/releases/download/" + ID + "-v" + Version + "/"
)

type App struct{ Platform, URL, Size, SHA256 string }

// Apps has one entry per platform; without a URL there is nothing to download yet.
var Apps = []App{
	{"windows", releases + Name + "-Setup.exe", "12 MB", "345e2e5c938232b840476abcd4c59778fca783ebbcf6ce5b0c5da4aa19195191"},
	{"mac", releases + Name + ".dmg", "36 MB, macOS 26 or later", "49d0985a4449139d37383761456d9202e4c27a56e0c39ad848ab1c1a603db78b"},
	{"linux", "", "", ""},
	{"android", releases + Name + ".apk", "15 MB", "c7342d562b89d6e3ebec83774e1eacb3f2519692ed4f2ad197365334c9be6d21"},
}
