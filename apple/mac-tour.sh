#!/bin/sh
# Pictures of every screen of the Mac app, light and dark, in build/mac-tour, and a check of
# what can be done with files. Works over SSH too. The app gets a home folder of its own.
#   apple/mac-tour.sh [keep] [hands|links|reveal|see]   keep: stay signed in from the last time
#                                                       hands: only dragging, pasting, Quick Look and sheets
#                                                       links: only links to files of this Mac
#                                                       reveal: only Show in Folder, with pictures and films of the screen while it lights up
#                                                       see: opens a file of every kind, for see.sh
set -eu
export NETSPLINE_NO_BROWSER=1 # the tour signs in by itself
export NETSPLINE_FOLDER_DRIVE=1 # the location in Finder has its own test, finder-test.sh
HERE=$(cd "$(dirname "$0")" && pwd)
APP="$HERE/build/dd/Build/Products/Debug/Netspline.app"
OUT="$HERE/build/mac-tour" H="$HERE/build/mac-home" S=https://localhost:48824 D="$HERE/build/server"
# COPY_PHASE_STRIP: the program is stripped by Go already, and Xcode's strip refuses it
rm -f "$HERE/build/netspline-node" # one that trusts the server of the tests: that takes Go 1.27
(cd "$HERE/.." && CGO_ENABLED=0 go build -trimpath -o "$HERE/build/netspline-node" ./server)
xcodebuild -quiet -project "$HERE/Netspline.xcodeproj" -scheme 'Netspline Mac' -derivedDataPath "$HERE/build/dd" -destination 'generic/platform=macOS' CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= NETSPLINE_MAC_ID=com.netspline.desktop.tour COPY_PHASE_STRIP=NO build
rm -rf "$OUT"; mkdir -p "$OUT"
trap 'defaults delete com.netspline.desktop.tour 2> /dev/null || true' EXIT # the settings are the only thing that home doesn't hold
HANDS=; case " $* " in *" hands "*) HANDS=hands ;; *" links "*) HANDS="hands links" ;; *" reveal "*) HANDS=reveal ;; *" see "*) HANDS=see ;; esac
[ "$HANDS" != reveal ] || ONLY=1
if [ "${1:-}" != keep ]; then
  "$HERE/test-server.sh" scene
  rm -rf "$H"; mkdir -p "$H/Desktop" "$H/Documents/Taxes" "$H/Downloads" "$H/Pictures" "$H/Movies" "$H/Library"
  cp "$HERE/build/pictures/"*.jpg "$H/Pictures/" 2>/dev/null || true
  echo 'buy milk' > "$H/Documents/Shopping.txt"
fi
[ -z "${SEE:-}" ] || cp -R "$SEE" "$D/data/Photos/See"
"$HERE/knock.sh" > /dev/null & K=$!
trap 'kill $K; defaults delete com.netspline.desktop.tour 2> /dev/null || true' EXIT
CODE=$(curl -sSfk -b "$D/cookies" $S/api/app/invites -H "Origin: $S" -H 'X-Netspline: 1' -H 'Content-Type: application/json' -d '{"hours":1}' | sed 's/.*"code":"\([^"]*\)".*/\1/')
HOME="$H" CFFIXED_USER_HOME="$H" TOUR_CODE="$CODE" NETSPLINE_SERVER=$S GODEBUG=x509sslcertoverrideplatform=1 SSL_CERT_FILE="$D/cert.pem" \
  "$APP/Contents/MacOS/Netspline" --tour "$OUT" $HANDS 2> "$OUT/log" | tee "$OUT/said"
[ "$HANDS" != see ] || exit 0
grep -q '^ENDED' "$OUT/said" || { echo "the app ended before the tour did"; exit 1; }
[ -z "${ONLY:-}" ] || { ! grep -q 'WRONG\|FAILED' "$OUT/said"; exit; }
HOME="$H" CFFIXED_USER_HOME="$H" NETSPLINE_SERVER=$S GODEBUG=x509sslcertoverrideplatform=1 SSL_CERT_FILE="$D/cert.pem" \
  "$APP/Contents/MacOS/Netspline" --edit 2>> "$OUT/log" | tee "$OUT/edit"
grep -q '^ENDED' "$OUT/edit" || { echo "the app ended before its menus were tried"; exit 1; }
! grep -q 'WRONG\|FAILED' "$OUT/said" "$OUT/edit"
