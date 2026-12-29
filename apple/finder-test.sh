#!/bin/bash
# Netspline under Locations in Finder, on a Mac with a screen: turns it on and does with
# commands and with Finder what a person does, and compares every byte with what the other
# devices have. It installs a test app in Applications, and removes it at the end. Only for a
# Mac that nobody needs meanwhile. On GitHub's Mac the app is signed for that Mac only.
#   apple/finder-test.sh [folder for pictures and logs]
set -u
# What the system runs in the background gets an error for a file that isn't on the disk, instead
# of the file. On GitHub's Mac that is everything, so this begins again as a person's Terminal would.
if [ -z "${ABLE:-}" ]; then
  T=$(mktemp -d); printf '#include <sys/resource.h>\n#include <unistd.h>\n#include <stdio.h>\nint main(int n, char **a) { if (setiopolicy_np(IOPOL_TYPE_VFS_MATERIALIZE_DATALESS_FILES, IOPOL_SCOPE_PROCESS, IOPOL_MATERIALIZE_DATALESS_FILES_ON)) perror("policy"); execv(a[1], a + 1); return 1; }\n' > "$T/able.c"
  cc "$T/able.c" -o "$T/able" && ABLE=1 exec "$T/able" /bin/bash "$0" "$@"
fi
HERE=$(cd "$(dirname "$0")" && pwd)
OUT=${1:-$HERE/build/finder}; mkdir -p "$OUT"
D="$HERE/build/server" ST="$HERE/build/finder-state" S=https://localhost:48824 ID=com.netspline.desktop.test
APP="/Applications/Netspline.app" WORK=$(mktemp -d)
FAILED=0; BEGAN=$(date +%s)
[ ! -e "$APP" ] || [ "$(plutil -extract CFBundleIdentifier raw "$APP/Contents/Info.plist")" = "$ID" ] || { echo "there is a real $APP on this Mac"; exit 2; }
t() { perl -e 'alarm shift; exec @ARGV; exit 127' "$@"; } # a command that may take that long
say() { printf '%4ds  %s\n' $(($(date +%s) - BEGAN)) "$*"; }
ok() { say "ok     $*"; }
bad() { say "WRONG  $*"; FAILED=$((FAILED + 1)); }
check() { local w=$1; shift; if "$@" > /dev/null 2>> "$OUT/errors"; then ok "$w"; else bad "$w"; fi; }
until_() { local n=$1 w=$2 b; shift 2; b=$(date +%s); while ! "$@" > /dev/null 2>&1; do [ $(($(date +%s) - b)) -lt "$n" ] || { bad "$w (not within $n s)"; return 1; }; sleep 0.3; done; ok "$w, after $(($(date +%s) - b)) s"; }
put() { printf "$1" | t 30 tee "$2" > /dev/null || say "       (not written: $2)"; } # TEXT FILE
add() { printf "$1" | t 30 tee -a "$2" > /dev/null; }
same() { t 60 cmp "$1" "$2"; }
shot() { sleep "${2:-2}"; screencapture -x "$OUT/$1.png"; }
osa() { t 25 osascript -e "$1" 2>> "$OUT/errors"; }
dataless() { t 5 ls -lOd "$1" | grep -q dataless; }
here() { ! dataless "$1"; }
app() { curl -sSf -b "$ST/cookies" -X "$1" "$A$2" -H "Origin: $A" -H 'X-Netspline: 1' -H 'Content-Type: application/json' ${3:+-d "$3"}; }
drive() { app GET /api/app/state | python3 -c "import json,sys; d=json.load(sys.stdin)['drive']; print(d.get('$1',''))"; }
session() { # a second start asks the one that runs for an address that opens it once
  [ -f "$ST/app.json" ] && pgrep -f "$APP/Contents/MacOS/netspline-node" > /dev/null || return 1 # or this would be the first
  local U; U=$(sleep 1 | NETSPLINE_STATE="$ST" t 10 "$APP/Contents/MacOS/netspline-node" app --shell 2> /dev/null | sed -n 's/.*"url":"\([^"]*\)".*/\1/p' | head -1)
  pgrep -f "$APP/Contents/MacOS/Netspline" > /dev/null && [ -n "$U" ] || return 1
  A=$(echo "$U" | sed 's|\(http://[^/]*\).*|\1|'); rm -f "$ST/cookies"; curl -sf -c "$ST/cookies" "$U" > /dev/null; app GET /api/app/state > /dev/null 2>&1
}
running() { pgrep -f "$APP/Contents/MacOS/Netspline" > /dev/null; }
studio() { # the other device goes off and comes back
  if [ "$1" = off ]; then kill "$(sed -n 3p "$D/pid")"; sleep 1; return; fi
  GODEBUG=x509sslcertoverrideplatform=1 SSL_CERT_FILE="$D/cert.pem" NETSPLINE_ADDR=127.0.0.1:48825 NETSPLINE_PUBLIC_ADDR=127.0.0.1:48826 NETSPLINE_DATA="$D/data2" NETSPLINE_DROP="$D/drop2" \
    NETSPLINE_STATE="$D/state2" NETSPLINE_NAME=Studio nohup "$HERE/build/netspline" >> "$D/log2" 2>&1 &
  sed -i '' "3s/.*/$!/" "$D/pid"
}
menu() { # FOLDER WITH ONE FILE, WORDS: chooses that from the menu of the file, with the pointer and the keys
  osa 'tell application "Finder" to close every window'; t 10 open "$1"; sleep 2
  osa 'tell application "Finder" to set current view of front window to icon view'; osa 'tell application "Finder" to set bounds of front window to {40, 60, 980, 640}'; sleep 1
  "$WORK/click" 283 160 right; sleep 1.5; [ -z "${3:-}" ] || screencapture -x "$OUT/$3.png"
  osa "tell application \"System Events\" to keystroke \"$2\""; osa 'tell application "System Events" to key code 36'
}
finish() {
  kill $DOG 2> /dev/null
  say "ends"
  [ ! -f "$ST/app.json" ] || cp "$ST/../finder-app.log" "$OUT/" 2> /dev/null
  cp "$HOME/Library/Caches/Netspline/netspline.log" "$OUT/program.log" 2> /dev/null
  t 60 fileproviderctl dump "$ID.files" > "$OUT/dump.txt" 2>&1
  t 60 log show --last 40m --debug --style compact --predicate 'subsystem == "com.netspline.files"' > "$OUT/extension.log" 2>&1
  t 90 log show --last 40m --style compact --predicate 'subsystem == "com.apple.FileProvider" AND (messageType == error OR messageType == fault)' 2> /dev/null | grep -i "$ID" | tail -1500 > "$OUT/system.log"
  app POST /api/app/drive '{"on":false}' > /dev/null 2>&1
  osascript -e "tell application id \"$ID\" to quit" > /dev/null 2>&1; sleep 3; pkill -f "$APP/Contents/MacOS" 2> /dev/null
  for v in NETSPLINE_STATE NETSPLINE_NO_BROWSER NETSPLINE_DRIVE_TRACE GODEBUG SSL_CERT_FILE NETSPLINE_ADDR; do launchctl unsetenv $v; done
  "$HERE/test-server.sh" stop
  rm -rf "$APP" "$WORK"; defaults delete $ID > /dev/null 2>&1
}
trap finish EXIT
trap 'bad "it took too long"; exit 1' TERM
(sleep 1500; kill -TERM $$; sleep 60; kill -9 $$) > /dev/null 2>&1 & DOG=$!

# ---------- the app, and a server and another device on this Mac

say "builds"
"$HERE/test-server.sh" both > /dev/null || exit 1
rm -f "$HERE/build/netspline-node"; (cd "$HERE/.." && CGO_ENABLED=0 go build -trimpath -o "$HERE/build/netspline-node" ./server) || exit 1
xcodebuild -quiet -project "$HERE/Netspline.xcodeproj" -scheme 'Netspline Mac' -derivedDataPath "$HERE/build/dd-finder" -destination 'generic/platform=macOS' \
  CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= NETSPLINE_MAC_ID=$ID build || exit 1
rm -rf "$APP"; cp -R "$HERE/build/dd-finder/Build/Products/Debug/Netspline.app" "$APP"
codesign -d --entitlements - "$APP/Contents/PlugIns/NetsplineFiles.appex" 2>&1 | tail -8
rm -rf "$ST"; mkdir -p "$ST"
mkdir -p "$D/data/Documents/Many" "$D/data/Family/Deep/er"
(cd "$D/data/Documents/Many" && python3 -c 'for i in range(5000): open("file %04d.txt" % i, "w").write(str(i))')
head -c 1073741824 /dev/urandom > "$D/data/Family/film.bin"; printf 'deep\n' > "$D/data/Family/Deep/er/x.txt"
printf 'never opened\n' > "$D/data2/Drawings/Not here.txt"; printf 'opened before\n' > "$D/data2/Drawings/Here.txt"
launchctl setenv NETSPLINE_STATE "$ST"; launchctl setenv NETSPLINE_NO_BROWSER 1; launchctl setenv NETSPLINE_DRIVE_TRACE 1; launchctl setenv NETSPLINE_ADDR 127.0.0.1:0
launchctl setenv GODEBUG x509sslcertoverrideplatform=1; launchctl setenv SSL_CERT_FILE "$D/cert.pem"
t 30 open "$APP"
until_ 40 "the app runs" session || exit 1
CODE=$(curl -sSfk -b "$D/cookies" $S/api/app/invites -H "Origin: $S" -H 'X-Netspline: 1' -H 'Content-Type: application/json' -d '{"hours":1}' | sed 's/.*"code":"\([^"]*\)".*/\1/')
app PUT /api/app/server "{\"address\":\"$S\"}" > /dev/null; app POST /api/app/join "{\"code\":\"$CODE\"}" > /dev/null
signed() { app GET /api/app/state | grep -q '"phase":"ready"'; }
until_ 60 "signed in" signed || exit 1

# ---------- on

app POST /api/app/drive '{"on":true}' > "$OUT/on" 2>&1; cat "$OUT/on"; echo
app GET /api/app/state | python3 -c 'import json,sys; print(json.load(sys.stdin)["drive"])'
R=$(drive path); R=${R%/}
[ "$(drive kind)" = files ] && [ -d "$R" ] && ok "it is on, at ${R/$HOME/~}" || { bad "it isn't on"; exit 1; }
t 10 open "$R"; shot 01-before-enable 5
osa 'tell application "Finder" to set bounds of front window to {40, 60, 980, 640}'
cat > "$WORK/click.swift" <<'X'
import CoreGraphics
import Foundation
let p = CGPoint(x: Double(CommandLine.arguments[1])!, y: Double(CommandLine.arguments[2])!)
let right = CommandLine.arguments.count > 3
for (t, w) in [(CGEventType.mouseMoved, 0.3), (right ? .rightMouseDown : .leftMouseDown, 0.1), (right ? .rightMouseUp : .leftMouseUp, 0.3)] {
    CGEvent(mouseEventSource: CGEventSource(stateID: .hidSystemState), mouseType: t, mouseCursorPosition: p, mouseButton: right ? .right : .left)?.post(tap: .cghidEventTap)
    Thread.sleep(forTimeInterval: w)
}
X
swiftc "$WORK/click.swift" -o "$WORK/click" 2>> "$OUT/errors"
"$WORK/click" 933 131 # Enable, at the right of the line that says it isn't
shot 02-enabled 5
top() { t 10 ls "$R" | grep -q Studio; }
until_ 40 "the devices are folders" top || { shot 02-not; exit 1; }
t 10 ls -laO "$R"; t 20 ls -laO "$R/Atlas" "$R/Studio"
t 10 open "$R"; shot 03-devices 3

osa "tell application id \"$ID\" to activate"; osa 'tell application "System Events" to keystroke "," using command down'; shot 03-settings 3
osa 'tell application "System Events" to keystroke "w" using command down'

# ---------- looking and opening

F="$R/Atlas/Family" OF="$D/data/Family" M="$R/Atlas/Documents" OM="$D/data/Documents" W="$R/Studio/Drawings" OW="$D/data2/Drawings"
t 20 ls "$F" > /dev/null
check "a file that isn't here is only a name" dataless "$F/List.txt"
check "its content is the same" same "$F/List.txt" "$OF/List.txt"
check "after that it is here" here "$F/List.txt"
check "a folder in a folder" same "$F/Deep/er/x.txt" "$OF/Deep/er/x.txt"
B=$(date +%s.%N); N=$(t 60 ls "$M/Many" | wc -l | tr -d ' '); say "a folder with $N files, listed in $(echo "$(date +%s.%N) - $B" | bc) s"
[ "$N" = 5000 ] && ok "all 5000 are there" || bad "$N of 5000 are there"
t 10 open "$M/Many"; shot 04-many 4
check "one of the 5000" same "$M/Many/file 4711.txt" "$OM/Many/file 4711.txt"
B=$(date +%s); check "a file of 1 GB" t 400 cmp "$F/film.bin" "$OF/film.bin"; say "1 GB fetched and compared in $(($(date +%s) - B)) s"
t 10 open "$R/Atlas/Photos/Canada 2026"; shot 05-photos 6
t 60 cat "$W/Here.txt" > /dev/null

# ---------- changing here

put 'new here\n' "$F/New.txt"; until_ 30 "a new file is over there" same "$F/New.txt" "$OF/New.txt"
add 'more\n' "$F/New.txt"; until_ 30 "a file that grew" same "$F/New.txt" "$OF/New.txt"
put '' "$F/New.txt"; empty() { [ -f "$OF/New.txt" ] && [ ! -s "$OF/New.txt" ]; }; until_ 30 "a file that was emptied" empty
put 'full again\n' "$F/New.txt"; until_ 30 "and filled again" same "$F/New.txt" "$OF/New.txt"
put 'saved the careful way\n' "$F/.tmp-New"; t 60 mv "$F/.tmp-New" "$F/New.txt"; until_ 30 "saved by putting a new file in its place" same "$F/New.txt" "$OF/New.txt"
t 60 mv "$F/New.txt" "$F/Deep/Renamed.txt"; until_ 30 "renamed into another folder" same "$F/Deep/Renamed.txt" "$OF/Deep/Renamed.txt"
[ ! -e "$OF/New.txt" ] && ok "and gone where it was" || bad "it is still where it was"
t 60 mkdir -p "$F/One/Two"; put 1 "$F/One/Two/3.txt"; until_ 30 "folders in folders" same "$F/One/Two/3.txt" "$OF/One/Two/3.txt"
t 60 mv "$F/One" "$W/One"; until_ 60 "a folder moved to the other device" same "$W/One/Two/3.txt" "$OW/One/Two/3.txt"
gone() { [ ! -e "$1" ]; }; until_ 20 "and gone from the first" gone "$OF/One"
put 'x' "$F/$(printf 'cafe\xcc\x81').txt"; until_ 30 "an accent is stored the usual way" test -f "$OF/$(printf 'caf\xc3\xa9').txt"
t 60 mkdir "$F/Doc.pages" && put 'a' "$F/Doc.pages/Index.zip" && t 60 mkdir "$F/Doc.pages/Data" && put 'b' "$F/Doc.pages/Data/p.jpg"; until_ 30 "a package goes with all that is in it" same "$F/Doc.pages/Data/p.jpg" "$OF/Doc.pages/Data/p.jpg"
t 60 put bbbb "$F/Doc.pages/Index.zip"; until_ 30 "a file in it that changed" same "$F/Doc.pages/Index.zip" "$OF/Doc.pages/Index.zip"
C=/System/Applications/Calculator.app; [ ! -d $C ] || { t 60 cp -R $C "$F/Calc.app"; whole() { diff -r "$C" "$OF/Calc.app"; }; until_ 90 "a whole app" whole; }
t 10 open "$F"; mkdir -p "$OF/Theirs.pages/Data"; echo theirs > "$OF/Theirs.pages/Data/a"; theirs() { t 20 diff -r "$F/Theirs.pages" "$OF/Theirs.pages"; }; until_ 90 "a package from there" theirs
menu2() { osa 'tell application "Finder" to close every window'; mkdir -p "$F/Pack"; t 60 mv "$F/Doc.pages" "$F/Pack/Doc.pages"; until_ 30 "a package moves" same "$F/Pack/Doc.pages/Index.zip" "$OF/Pack/Doc.pages/Index.zip"
  menu "$F/Pack" "Remove" 07-menu-package; until_ 20 "Remove Download of a package" dataless "$F/Pack/Doc.pages"
  fetched() { t 30 diff -r "$F/Pack/Doc.pages" "$OF/Pack/Doc.pages"; }; until_ 30 "and it comes back whole" fetched
  echo theirs > "$OF/Pack/Doc.pages/Data/p.jpg"; until_ 90 "it changes there" fetched; }
menu2
put cccc "$F/Theirs.pages/Data/a"; until_ 30 "a package from there, changed here" theirs
twice() { ! t 20 ls "$F" "$F/Calc.app/Contents/PlugIns" | grep " 2\."; }; check "nothing is there twice" twice
t 60 ln -s List.txt "$F/link"; t 60 touch "$F/.DS_Store" "$F/._List.txt"; t 60 xattr -w com.apple.metadata:_kMDItemUserTags "$(printf '("Red\\n6")')" "$F/List.txt"; t 60 xattr -w com.netspline.try kept "$F/List.txt"
B=$(date +%s); t 60 mkdir "$F/Small"; for i in $(seq 300); do echo "small $i" > "$F/Small/$i.txt"; done
all300() { [ "$(ls "$OF/Small" | wc -l)" -eq 300 ] && diff -r "$F/Small" "$OF/Small"; }; until_ 120 "300 small files" all300; say "in $(($(date +%s) - B)) s"
B=$(date +%s); head -c 1073741824 /dev/urandom > "$WORK/up.bin"; t 60 cp "$WORK/up.bin" "$F/up.bin"
until_ 400 "1 GB sent" same "$WORK/up.bin" "$OF/up.bin"; say "in $(($(date +%s) - B)) s with making it"
[ -e "$OF/.DS_Store" ] || [ -e "$OF/._List.txt" ] && bad "junk was sent" || ok "what systems leave everywhere isn't sent"
[ -L "$F/link" ] && ok "a symlink stays here" || bad "the symlink is gone"
[ "$(t 60 xattr -p com.netspline.try "$F/List.txt")" = kept ] && ok "an extended attribute stays here" || bad "the attribute is gone"
t 60 xattr "$F/List.txt"
put 'x' "$R/no.txt"; put 'x' "$R/Atlas/no.txt"; sleep 3; t 60 ls -la "$R/Atlas" | head -12; [ -e "$D/data/no.txt" ] && bad "a file was stored outside of the folders" || ok "nothing is stored outside of the shared folders"
t 60 rm -f "$R/no.txt" "$R/Atlas/no.txt"
t 10 open "$F"; shot 06-family 4
osa "tell application \"Finder\" to delete (POSIX file \"$F/Deep/Renamed.txt\" as alias)"; until_ 30 "deleted in Finder" gone "$OF/Deep/Renamed.txt"
t 60 rm -r "$F/Small"; until_ 60 "a folder deleted with a command" gone "$OF/Small"
curl -sSk -b "$D/cookies" "$S/api/trash" | grep -q 'Renamed.txt' && ok "it is in the trash of its device" || say "       (the trash of the device wasn't looked at)"

t 60 find "$OF/Doc.pages" "$F/Doc.pages"

# ---------- changing there

I=$(t 60 stat -f %i "$F/List.txt")
mv "$OF/List.txt" "$OF/Deep/Shopping.txt"; until_ 40 "renamed there: the new name is here" test -f "$F/Deep/Shopping.txt"
[ "$(t 60 stat -f %i "$F/Deep/Shopping.txt" 2> /dev/null)" = "$I" ] && here "$F/Deep/Shopping.txt" && ok "and it is still the same file, not fetched again" || bad "it is another file"
printf 'changed there\n' > "$OF/Deep/Shopping.txt"; until_ 40 "changed there" same "$F/Deep/Shopping.txt" "$OF/Deep/Shopping.txt"
printf 'n\n' > "$OF/Deep/From there.txt"; until_ 90 "new there" same "$F/Deep/From there.txt" "$OF/Deep/From there.txt"
rm "$OF/Deep/From there.txt"; until_ 90 "deleted there" gone "$F/Deep/From there.txt"
printf 'one\n' > "$OF/Both.txt"; until_ 40 "a file for two" same "$F/Both.txt" "$OF/Both.txt"
printf 'their version, longer\n' > "$OF/Both.txt"; put 'mine\n' "$F/Both.txt"
both() { cat "$OF"/Both*.txt | grep -q 'their version' && cat "$OF"/Both*.txt | grep -q '^mine'; }; until_ 40 "both versions are over there" both
bothhere() { t 60 cat "$F"/Both*.txt | grep -q 'their version' && t 60 cat "$F"/Both*.txt | grep -q '^mine'; }; until_ 40 "and here" bothhere; t 60 ls "$F" | grep Both

# ---------- Finder's own commands

t 60 mkdir "$F/Alone"; put 'one\n' "$F/Alone/One.txt"; until_ 30 "a folder with one file" same "$F/Alone/One.txt" "$OF/Alone/One.txt"
menu "$F/Alone" "Remove" 07-menu-here; until_ 20 "Remove Download" dataless "$F/Alone/One.txt"
menu "$F/Alone" "Download" 07-menu-there; until_ 20 "Download Now" here "$F/Alone/One.txt"
sleep 5; menu "$F/Alone" "Remove"; until_ 20 "Remove Download again" dataless "$F/Alone/One.txt"
menu "$F/Alone" "Keep" 07-menu-keep; until_ 30 "Keep Downloaded fetches it" here "$F/Alone/One.txt"; menu "$F/Alone" "Nothing" 07-menu-kept; osa 'tell application "System Events" to key code 53'

# ---------- the other device is off

studio off
awaynow() { app GET /api/app/state | python3 -c 'import json,sys; sys.exit(any(d["name"]=="Studio" and d["online"] for d in json.load(sys.stdin)["devices"]))'; }
until_ 90 "Studio is off" awaynow
check "what is here opens" test "$(t 10 cat "$W/Here.txt")" = "opened before"
B=$(date +%s); t 60 cat "$W/Not here.txt" > "$OUT/off" 2>&1; cat "$OUT/off"; say "what isn't here says so after $(($(date +%s) - B)) s"
grep -q 'never opened' "$OUT/off" && bad "it was opened from a device that is off"
t 10 open "$W"; sleep 2; t 10 open "$W/Not here.txt"; shot 08-off 6; osa 'tell application "System Events" to key code 36'
put 'written while it was off\n' "$W/Here.txt"; put 'new while it was off\n' "$W/Later.txt"
sleep 8; app GET /api/app/drive/outbox; echo; say "waiting: $(drive pending), failed: $(drive failed)"; shot 09-waiting 1
studio on
until_ 150 "it is sent once Studio is back" same "$W/Here.txt" "$OW/Here.txt"; until_ 60 "and the new one" same "$W/Later.txt" "$OW/Later.txt"
until_ 60 "and what wasn't here opens" same "$W/Not here.txt" "$OW/Not here.txt"

# ---------- the app isn't running

t 10 open "$F/Deep"; printf 'p\n' > "$OF/Deep/Quit.txt"; until_ 40 "one more file there" test -e "$F/Deep/Quit.txt"
osa "tell application id \"$ID\" to quit"; stopped() { ! running; }; until_ 30 "the app ends" stopped
check "what is here opens without the app" test "$(t 10 cat "$W/Here.txt")" = "written while it was off"
t 30 cat "$F/Deep/Quit.txt"; t 10 open "$F/Deep"; shot 10-app-ended 4
osa 'tell application "TextEdit" to quit'; put 'without the app\n' "$F/Deep/Alone.txt"
t 30 open "$APP"; until_ 40 "the app runs again" session; until_ 60 "what was written meanwhile is sent" same "$F/Deep/Alone.txt" "$OF/Deep/Alone.txt"
until_ 40 "and the rest opens again" same "$F/Deep/Quit.txt" "$OF/Deep/Quit.txt"
printf 'k\n' > "$OF/Deep/Killed.txt"; until_ 40 "another" test -e "$F/Deep/Killed.txt"
pkill -9 -f "$APP/Contents/MacOS"; sleep 2
B=$(date +%s); t 60 cat "$F/Deep/Killed.txt" > "$OUT/killed" 2>&1; cat "$OUT/killed"; say "after a crash, $(($(date +%s) - B)) s"
running && ok "opening a file started the app" || bad "the app wasn't started"
shot 11-after-crash 2
running || t 30 open "$APP"
until_ 60 "it runs after the crash" session; until_ 60 "and the file opens" same "$F/Deep/Killed.txt" "$OF/Deep/Killed.txt"

# ---------- in another app's Open dialog

t 10 open -a TextEdit; sleep 3; osa 'tell application "System Events" to keystroke "o" using command down'; shot 12-open-dialog 4; osa 'tell application "System Events" to key code 53'; osa 'tell application "TextEdit" to quit'

# ---------- off, with something that wasn't sent

studio off; until_ 90 "Studio is off again" awaynow
put 'not sent yet\n' "$W/Unsent.txt"; sleep 6
app POST /api/app/drive '{"on":false}'; echo; E=$(drive error); echo "$E"
P=${E##* in }; t 20 find "$P"; [ -d "$R" ] && bad "the location is still there" || ok "the location is gone"
P=${E##* in }; [ -n "$E" ] && grep -rq 'not sent yet' "$P" && ok "what wasn't sent is kept" || bad "what wasn't sent is lost"
shot 13-gone 3; case "$P" in "$HOME/Library/CloudStorage/"?*) t 60 rm -rf "$P" ;; esac

# ---------- on again, and then the app is thrown away

studio on; app POST /api/app/drive '{"on":true}'; echo; R=$(drive path)
again() { t 10 ls "$R/Atlas/Family" | grep -q film.bin; }; until_ 60 "on again, without asking again" again || { t 10 open "$R"; shot 14-again 4; }
osa "tell application id \"$ID\" to quit"; until_ 30 "the app ends" stopped
mv "$APP" "$WORK/thrown away.app"; sleep 15; t 10 ls -la "$HOME/Library/CloudStorage"; t 10 ls "$R" "$R/Atlas/Family"; t 10 open "$HOME"; shot 15-thrown-away 3
rm -rf "$WORK/thrown away.app"; sleep 20; t 10 ls -la "$HOME/Library/CloudStorage"; t 10 cat "$R/Atlas/Family/List.txt"; pluginkit -m -p com.apple.fileprovider-nonui | grep netspline; t 10 open "$HOME"; shot 16-deleted 3

[ $FAILED -eq 0 ] && say "everything works" || say "$FAILED things don't work"
exit $FAILED
