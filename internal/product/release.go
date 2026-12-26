package product

// The published apps that a server offers for download. NETSPLINE_CONNECT_DOWNLOADS_FILE
// replaces them. A new release changes this file and nothing else.
const (
	Version  = "0.1.5"
	releases = "https://github.com/xattribution/netspline/releases/download/" + ID + "-v" + Version + "/"
)

type App struct{ Platform, URL, Size, SHA256 string }

// Apps has one entry per platform; without a URL there is nothing to download yet.
var Apps = []App{
	{"windows", releases + Name + "-Setup.exe", "11 MB", "b2754358c1a9c8692996a01d4075fcd930ba56fd2ebfd74bd90dd8b11450f697"},
	{"mac", releases + Name + ".dmg", "29 MB, macOS 26 or later", "eb2385e13a5133f5aab6a38e64c7d6db3f151bf0fa6c4f64c2547e30db430d4f"},
	{"linux", "", "", ""},
	{"android", releases + Name + ".apk", "15 MB", "563745d6708cb56ad3afcc61ae67289c5ee102433c8b58a4c092e7f4ee01ce95"},
}
