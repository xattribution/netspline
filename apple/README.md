# Netspline for iPhone, iPad and Mac

One SwiftUI code base in Apple's own controls. iOS 26, iPadOS 26 and macOS 26 or newer, because the system draws Liquid Glass from there on.

| | |
|---|---|
| `NetsplineKit/` | The calls of the app (the same that `server/web/app` makes) as Swift functions. `Netspline` is what screens use. Below it is a `Wire`: `Inside` or `Program` |
| `App/` | The screens and the model. `Engine.swift` is the only file that knows which of the two it is. `Desk.swift` is what one window shows and where it can go. `Memory.swift` keeps what was seen for the next start and for times without a connection. `Phone/` is only for iPhone and iPad: photo backup, time in the background, Quick Look and the player. `Mac/` is only for the Mac: the window with its sidebar, table, icons and preview, menus, settings, first start, menu bar item, drag and drop |
| `Share/`, `Handover/` | Netspline in the share sheet of other apps, and what it and the app leave for each other |
| `Finder/`, `NetsplineKit/Sources/NetsplineFiles` | Netspline under Locations in Finder: an extension that is only a name, and what it does, in the package so that it can be tested. `App/Mac/Location.swift` adds and removes the location |
| `Netspline.xcodeproj` | The targets **Netspline** (iPhone and iPad, `com.netspline.app`), **Netspline Share** (`com.netspline.app.share`, inside it), **Netspline Mac** (`com.netspline.desktop`), **Netspline Files** (`com.netspline.desktop.files`, inside it) and **UITests**. New files in these folders belong to them by themselves |
| `../server/lib.go` | The program as a library, only in builds with the tag `applib` |

**iPhone and iPad** have the program inside the app (`Inside`). A call goes straight to the handler, without a port that other apps could reach and that would die whenever the system suspends the app.

Which way leads to a device, over the home network, Tailscale, another VPN or the server, is the program's business on both (`ways.go`). `Moves` hears from the system when the network changes and tells it, so it needn't look every two seconds and also notices another network with the same address.

**The Mac** has it as a process of its own next to the app (`Program`), with the folders and the files of the other devices.

## A wide window on an iPad

`Root.swift` says whether a window of an iPad is wide (`\.wide`), and the screens that differ then ask for that. A narrow one is the app of the iPhone.

- A folder has columns with headings that sort (`Columns.swift`, `FolderWide.swift`) and a preview beside it (`Beside.swift`, which the Mac has too). A tap shows a file there, and the button in the preview shows it over the whole window. Without the preview a tap does that.
- What is chosen and the way one went are kept in `Desk`, so they stay when the window gets narrow or the iPad is turned. The places that only the sidebar has are then a step from Files, and have their own line again when the sidebar is back (`settle`).

## Looking at files

On the Mac a double click opens the file itself where there is one: in a folder of this Mac, or in the drive when it is on. Otherwise the app shows it, because a change made to a copy would be lost.

- **Photos** come as large as the screen first, made by the device that has them. On the Mac they are in Quick Look. The iPhone has a viewer of its own (`Phone/Album.swift`) that fetches the file itself when someone goes close, or at once when the connection costs nothing.
- **Films and sound** (`Film.swift`) go to the system's player, which asks for the parts it needs. What it can't open, such as MKV, comes in pieces from the device, as HLS. The player fetches those over HTTP only, so `Relay` in NetsplineKit answers at 127.0.0.1 for as long as the film is open, under an address nobody else on the device can guess. The sound tracks and subtitles of the film are in the player's own menu, also those of files next to it. On the Mac films have a window (`Mac/Screen.swift`).
- **Documents** go to Quick Look. `Shown.swift` says what stands for a file there when Quick Look doesn't know it: archives, books and some documents are a page the device makes, and a text of an unknown kind gets a name that says it is text.
- What none of this shows is handed to the app the Mac has for it, as a copy that can't be changed, or to the share sheet on an iPhone. Programs and scripts never are.

`apple/see.sh DIR mac` and `apple/see.sh DIR "iPhone 18 Pro"` open a file of every kind and write down what was on screen, how long it took, and a picture of each. `ci/view/samples.py` makes the files.

## Pointer, keys and dragging on an iPad

`Phone/Reach.swift` stands behind the lists and icons and gives them what UIKit has for this: several files in one drag, folders that take what is let go on them and open when one stays over them, choosing with a click, with a frame drawn by the pointer or with two fingers, and the arrows. Rows and icons say with `hand` where they are. A click chooses and a double click opens, but a finger opens at once, and in a narrow window a click does too.

What is dragged carries the file for other apps, which is fetched when they take it, and for Netspline only its device and path. So within a device it is moved there, and to another device it is copied, without coming to the iPad. `Carried.swift` has this for the Mac too.

Copy, Paste and Select All of the menu bar are the system's and ask the folder on screen. The other menus are in `Phone/Menus.swift`. `Phone/Windows.swift` brings each window back to where it was.

## The location in Finder

The system starts the extension when it needs it and ends it as it likes, so the extension keeps nothing except the way to the program (`Hand.swift`). `Files.swift` answers the calls of `NSFileProviderReplicatedExtension`, `Lister.swift` lists folders and changes, `Line.swift` talks to the program. How the program's side works is in `docs/CONNECT.md`.

- When the app quits, it disconnects the location, and Finder shows why at the top of its window. When the app isn't there for another reason, such as a crash, and a person opens something that has to be fetched, the extension starts it.
- Tags, extended attributes and the like stay on this Mac: the program keeps them for the system in `extra`.
- Symbolic links can't be stored on other devices. The file stays here and Finder marks it.

**Signing.** The extension has two rights, `com.apple.security.app-sandbox`, without which macOS doesn't load an extension, and `com.apple.security.network.client`, for loopback. Neither needs a provisioning profile. It has no app group: Apple's examples share a folder that way, and here the app tells the extension over XPC. Apple's technote TN3125 counts the sandbox rights among those that need no profile. Others who sell such an extension outside of the App Store do the same: Nextcloud's and Mountain Duck's have these two rights and a group that begins with the team, the hardened runtime, a notary's ticket, and no profile. `mac.sh` signs the extension first, with `Info/Files.entitlements`, then the app, and `mac-check.sh` looks at both afterwards: the team, the identifiers, the hardened runtime, and that no right needs a profile. The team is read from the signature at run time, and then both sides only talk to a program of the same team.

**Trying it.** `apple/finder-test.sh` does with commands and Finder what a person does, on GitHub's Mac, with pictures. The app is signed ad hoc there, and System Integrity Protection is off. So that doesn't show whether a Mac with protection on takes the release: whether Gatekeeper and the notary accept the extension, and whether the check of the team lets the two talk. Look at that with a signed build before a release: turn the drive on, click Enable in Finder, open a file.

`apple/finder-attack.sh` tries to lose data there: it kills the program, the app, the extension and the system's own part while files are on their way, breaks the connection, changes the same things on both sides, uses odd names, and asks for the files as someone else. `CONF=Release` tries the release build with the hardened runtime. It takes up to an hour, or about 10 minutes for one of its parts, and CI doesn't run it. `finder-lib.sh` is what both scripts begin with.

## Building

Needs Xcode 27, and Go in the PATH.

```
apple/build-go.sh          # the library for iPhone, simulator and tests, and the Mac's program
xcodebuild -project apple/Netspline.xcodeproj -scheme Netspline -destination 'generic/platform=iOS Simulator' build
xcodebuild -project apple/Netspline.xcodeproj -scheme 'Netspline Mac' -destination 'generic/platform=macOS' build
```

Add `NETSPLINE_SERVER=https://connect.example.com` for the server the iPhone app signs in to by itself. Without it the first screen asks for one.

On a server someone chose, signing in and **Add this device** on its page is all: that is five taps with the one the system asks, and an address to type. `test1SignIn` counts them, and fails when anything else is asked. On the build's own server another device types six digits, which `digitsOnTheAppsOwnServer` tries.

```
apple/test.sh                       # NetsplineKit against a real server on this Mac, both ways
apple/simulator.sh "iPhone 18 Pro"  # the app itself: sign in, open, send, be suspended and come back, a link for certain people
apple/simulator.sh "iPad Pro 11-inch (M5)"  # on an iPad: the same and links, turning, the preview, sorting, choosing, dragging, keys, a second window
go test -tags applib -run TestLib ./server # the library alone, on any system
```

`linkForTwoPeople` and `nobodyElseGetsIn` try the doors: a stranger with a link that is for two others, a browser that was left signed in, an answer meant for another device, another person of the same server, and a device that was taken off the list. `mail.py` is the mail server for the codes people get.

`simulator.sh` runs `PhoneTests` on an iPhone and `PadTests` on an iPad. Both begin with `AppTests`, which signs in. It leaves a picture of each step in `apple/build/pictures-of-tests`. It puts the certificate of its test server on that simulator, and nothing on the Mac.

To look at the screens rather than test them:

```
apple/tour.sh "iPhone 18 Pro" light dark large solid   # a picture of every screen, in build/tour
apple/tour.sh "iPhone Duo" folded open
apple/more.sh "iPhone 18 Pro" photos share approve "iPad Pro 11-inch (M5)"
```

`tour.sh "iPhone 18 Pro" many jump audit away` runs `LookTests`: a folder with 5000 files and how long it takes, Show in Folder for a link and for one of those files, the system's own check of contrast and type, and the app with devices that stop answering and a start without them. `knock.sh` is a Mac that asks to join, for the pictures of that.

`apple/pad.sh "iPad Pro 11-inch (M5)" portrait across across-dark portrait-large window` does it for an iPad (`PadTour`): held upright or across, in the dark, with large type, and with a window as narrow as an iPhone's over another app. `PAD_ONLY="Folder Share"` takes only some screens. `welcome` and `empty` are the screens before signing in and those with nothing on them, and `apple` takes the same of Apple's own Files, to compare. On GitHub's Macs one of these takes about 40 minutes, so give each a run of its own.

`apple/hands.sh "iPad Pro 11-inch (M5)" across portrait-dark` runs `HandsTests`, which click, drag and press keys on an iPad and then look at the files on the server. `PAD_ONLY="Band Menus"` takes only some of them.

The pictures in the folders are the system's own, made once in `build/pictures`. `tour.sh` starts its own server with links, visits and two AIs on it (`test-server.sh scene`) and signs in once for each simulator. `more.sh` tests photo backup, sharing from the Photos app and approving the Mac of `knock.sh`, which signs in as an earlier version did.

For the Mac, also over SSH with nobody signed in at its screen:

```
apple/mac-tour.sh       # a picture of every screen in build/mac-tour, and a check of keys, moving, copying, undo and the drive as a folder
apple/mac-tour.sh keep hands   # only dragging, copy and paste, Quick Look and closing sheets, signed in from the last time. "fresh hands" signs in anew
apple/finder-test.sh    # the location in Finder; only on a Mac nobody uses meanwhile
apple/finder-attack.sh DIR kill   # the same, and tries to lose data
apple/mac-tour.sh keep reveal  # only Show in Folder. It films the screen while the item lights up, so someone has to be signed in at it
apple/mac-update.py /Applications/Netspline.app dist/mac/Netspline.app build/netspline-connect   # an update keeps sign-in, folders and drive
```

Both give the app a home folder of its own in `build`; only its settings are kept by macOS elsewhere, and the first deletes its own. The views draw themselves there, so glass is missing in the pictures, text on it is black in the dark, and the line chosen in the sidebar is painted by the tour. Real drags need a permission that a Mac reached over SSH doesn't have. The views are told of a drag the way AppKit does it (`Hands.swift`), and what they offer is written to a folder as Finder would have it written. On GitHub's Macs, which have that permission, the job `mac-app` carries files with the real pointer too, within the window, to the Desktop and back. `TOUR_DESKTOP` names the Desktop it may use; leave it out on a Mac someone works on. `mac-tour.sh` needs Go 1.27, because only its programs trust the certificate of the test server. `Netspline --menus` of a debug build prints the menus with their keys.

`desktop/package/mac.sh` makes the disk image from this app, signed and notarized when it is told how.

What each app does with the interfaces Apple wants reasons for is in `App/PrivacyInfo.xcprivacy` and `Share/PrivacyInfo.xcprivacy`. Without them an upload is refused.

Before the first build for a real iPhone, `com.netspline.app`, `com.netspline.app.share` and the App Group `group.com.netspline.app` have to be registered at Apple. Without the group the share sheet says that nobody is signed in.

## What iOS doesn't allow, and what is done instead

- **Nothing runs while the app is suspended.** The phone isn't reachable for other devices then, and is shown as off to them. That is why it shares no folders. Coming back, `wake` looks for every connection afresh, and calls wait up to eight seconds for that, so a tap in the first second doesn't say that a device is off.
- **A transfer stops with the app, unless the system gives it time.** What a person sends asks for that (`BGContinuedProcessingTask`): the system shows the progress and a way to stop it. If it says no, there is half a minute. Then the transfer waits and goes on from the same piece when the app is back, also after it was ended. Uploads by the system itself (background `URLSession`) don't fit: they send a finished file to a web address, while ours are sealed piece by piece with keys that change with each session.
- **Photos are backed up while the app is open, and when the system lets it** (`BGProcessingTask`), often at night while charging. Simulators run no background tasks, so this has to be tried on a real iPhone.
- **The share sheet can't send by itself.** The program runs once, in the app. The share extension puts the files in the App Group's folder with the folder they are for, and leaves a notification that opens the app, which sends them. The system also lets the app do it in its own time.
- **No direct connection from outside the home.** `netspline-tether` is a program of its own, and iOS starts none. At home and in a VPN the phone reaches devices directly, elsewhere through the server. The way there is the library of tethersys, as Android has it.
- **No push.** Without Apple's push service nobody can wake the app to ask for an approval. Notifications come while it runs and when the system lets it look for news, at most every quarter of an hour and often much later.
- **A backup doesn't bring the account along.** The device's key is in the Keychain for this device only. A new iPhone signs in like any other device.
