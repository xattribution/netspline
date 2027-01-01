#!/bin/sh
# Opens a file of every kind in the app, says what was on screen then and how long it took, and
# takes a picture of each. They come to build/see/mac or build/see/<name of the simulator>.
#   apple/see.sh DIR mac | "iPhone 18 Pro"
# DIR has folders of samples: ci/view/samples.py makes them, and the small ones lie in
# internal/{media,picture,paper}/testdata. Run build-go.sh first. With CHECK=1 it fails when a
# file that opened before (see.txt) doesn't any more.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
SEE=$(cd "$1" && pwd) ON=$2
OUT="$HERE/build/see/$ON"
mkdir -p "$OUT"
# files made to do harm, and whoever they want to talk to: nobody may get there
python3 -u -c '
import http.server, sys
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(s): print("CALLED", s.path); s.send_response(200); s.end_headers()
    do_HEAD = do_GET
    def log_message(*a): pass
http.server.ThreadingHTTPServer(("127.0.0.1", 48899), H).serve_forever()' > "$OUT/called" & CALLS=$!
trap 'kill $CALLS' EXIT
rm -rf "$SEE/hard"; node "$HERE/../ci/view/hard.mjs" "$SEE/hard" http://127.0.0.1:48899
shoot() { # a picture whenever the app asks for one
  while :; do
    for W in "$1"/*.want; do
      P=${W%.want}.png
      [ -e "$W" ] && [ ! -e "$P" ] || continue
      if [ "$ON" = mac ]; then screencapture -x "$P" 2>/dev/null || : > "$P"; else xcrun simctl io "$ON" screenshot "$P" > /dev/null 2>&1 || : > "$P"; fi
    done
    sleep 0.1
  done
}
if [ "$ON" = mac ]; then
  shoot "$HERE/build/mac-tour" & S=$!
  trap 'kill $S $CALLS' EXIT
  SEE="$SEE" "$HERE/mac-tour.sh" fresh see
  cp "$HERE/build/mac-tour/"* "$OUT/"
else
  xcrun simctl bootstatus "$ON" -b > /dev/null # before the server, whose sign-in is only good for a code while it is new
  "$HERE/test-server.sh" scene
  D="$HERE/build/server" S=https://localhost:48824
  cp -R "$SEE" "$D/data/Photos/See"
  xcrun simctl uninstall "$ON" com.netspline.app || true
  xcrun simctl keychain "$ON" add-root-cert "$D/cert.pem"
  xcrun simctl install "$ON" "$HERE/build/dd/Build/Products/Debug-iphonesimulator/Netspline.app"
  CODE=$(curl -sSfk -b "$D/cookies" $S/api/app/invites -H "Origin: $S" -H 'X-Netspline: 1' -H 'Content-Type: application/json' -d '{"hours":1}' | sed 's/.*"code":"\([^"]*\)".*/\1/')
  shoot "$OUT" & P=$!
  trap 'kill $P $CALLS' EXIT
  SIMCTL_CHILD_SEE="$OUT" SIMCTL_CHILD_SEE_SERVER=$S SIMCTL_CHILD_SEE_CODE="$CODE" xcrun simctl launch --console-pty --terminate-running-process "$ON" com.netspline.app | tee "$OUT/said"
fi
grep -q '^SEE done' "$OUT/said" || { echo "it didn't get to the end"; exit 1; }
[ ! -s "$OUT/called" ] || { echo "A file loaded something from elsewhere:"; cat "$OUT/called"; exit 1; }
[ -z "${CHECK:-}" ] || python3 "$HERE/../ci/view/seen.py" "$OUT/said" "$ON"
