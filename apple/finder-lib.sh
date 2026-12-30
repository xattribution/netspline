# What finder-test.sh and finder-attack.sh begin with: builds and installs a test app, signs it in,
# turns the drive on and clicks Enable in Finder. It is read by them, not run.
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
APP="/Applications/Netspline.app" WORK=$(mktemp -d) CONF=${CONF:-Debug} # or Release, with the hardened runtime
export NETSPLINE_WATCH=true # the server notices changes on its disk, as one on Linux does; on a Mac it only does when asked to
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
  cp "$HOME/Library/Caches/Netspline/netspline.log" "$OUT/program.log" 2> /dev/null; cp "$D/log" "$OUT/atlas.log"; cp "$D/log2" "$OUT/studio.log"
  t 60 fileproviderctl dump "$ID.files" > "$OUT/dump.txt" 2>&1
  t 60 log show --last 40m --debug --style compact --predicate 'subsystem == "com.netspline.files"' > "$OUT/extension.log" 2>&1
  t 90 log show --last 40m --style compact --predicate 'subsystem == "com.apple.FileProvider" AND (messageType == error OR messageType == fault)' 2> /dev/null | grep -i "$ID" | tail -1500 > "$OUT/system.log"
  t 60 log show --last 40m --style compact --predicate 'subsystem == "com.apple.FileProvider" AND (eventMessage CONTAINS "database" OR eventMessage CONTAINS "disabling")' > "$OUT/locked.log" 2>&1
  app POST /api/app/drive '{"on":false}' > /dev/null 2>&1
  osascript -e "tell application id \"$ID\" to quit" > /dev/null 2>&1; sleep 3; pkill -f "$APP/Contents/MacOS" 2> /dev/null
  for v in NETSPLINE_STATE NETSPLINE_NO_BROWSER NETSPLINE_DRIVE_TRACE GODEBUG SSL_CERT_FILE NETSPLINE_ADDR; do launchctl unsetenv $v; done
  "$HERE/test-server.sh" stop
  rm -rf "$APP" "$WORK"; defaults delete $ID > /dev/null 2>&1
}
trap finish EXIT
trap 'bad "it took too long"; exit 1' TERM
(sleep ${MOST:-1500}; kill -TERM $$; sleep 60; kill -9 $$) > /dev/null 2>&1 & DOG=$!

# ---------- the app, and a server and another device on this Mac

say "builds"
"$HERE/test-server.sh" both > /dev/null || exit 1
rm -f "$HERE/build/netspline-node"; (cd "$HERE/.." && CGO_ENABLED=0 go build -trimpath -o "$HERE/build/netspline-node" ./server) || exit 1
xcodebuild -quiet -project "$HERE/Netspline.xcodeproj" -scheme 'Netspline Mac' -derivedDataPath "$HERE/build/dd-finder" -destination 'generic/platform=macOS' \
  -configuration "$CONF" CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= NETSPLINE_MAC_ID=$ID COPY_PHASE_STRIP=NO build || exit 1
rm -rf "$APP"; cp -R "$HERE/build/dd-finder/Build/Products/$CONF/Netspline.app" "$APP"
if [ "$CONF" = Release ]; then # signed as desktop/package/mac.sh does it, but for the identity
  codesign --force --options runtime --sign - --entitlements "$HERE/Info/Files.entitlements" "$APP/Contents/PlugIns/NetsplineFiles.appex" || exit 1
  for f in netspline-node Netspline; do codesign --force --options runtime --sign - "$APP/Contents/MacOS/$f" || exit 1; done
  codesign --force --options runtime --sign - "$APP" && codesign --verify --deep --strict "$APP" || exit 1
fi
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

! declare -F before > /dev/null || before # what the script wants to do first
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

