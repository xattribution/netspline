package product

// The published apps that a server offers for download. NETSPLINE_CONNECT_DOWNLOADS_FILE
// replaces them. A new release changes this file and nothing else.
const (
	Version  = "0.1.6"
	releases = "https://github.com/xattribution/netspline/releases/download/" + ID + "-v" + Version + "/"
)

type App struct{ Platform, URL, Size, SHA256 string }

// Apps has one entry per platform; without a URL there is nothing to download yet.
var Apps = []App{
	{"windows", releases + Name + "-Setup.exe", "11 MB", "261c7fc978656df4a9c1c0e85bef3198f5a34fe7c8f8c57949ad6e47368f91b3"},
	{"mac", releases + Name + ".dmg", "30 MB, macOS 26 or later", "352208e93b57bcb287a6ff59bc7841210cdbc203973f8eebd50d62b8e300c243"},
	{"linux", "", "", ""},
	{"android", releases + Name + ".apk", "15 MB", "39c125d94d2411b4212361906c106b8447dead37451f128aee5011e5c657e46b"},
}
