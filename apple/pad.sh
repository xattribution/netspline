#!/bin/sh
# Pictures of every screen on an iPad, for looking at them. They come to build/pad/<simulator>, or $PAD_OUT.
#   apple/pad.sh "iPad Pro 11-inch (M5)" portrait across across-dark portrait-large window apple
# Each word is the way it is held, with -dark, -large or -solid after it. "window" makes the
# window as narrow as an iPhone, "apple" takes Apple's own Files to compare with, and "empty",
# only before the others, signs in to a server with nothing on it.
# PAD_ONLY="Folder ViewPhoto" does only these tests of PadTour.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
PAD=$1; shift
D=${PAD_OUT:-$HERE/build/pad/$PAD}
mkdir -p "$D"
if ! xcrun simctl list devices booted | grep -qF "$PAD ("; then # the first start of all takes longer than a test waits
  xcrun simctl bootstatus "$PAD" -b > /dev/null
  xcrun simctl install "$PAD" "$HERE/build/dd/Build/Products/Debug-iphonesimulator/Netspline.app"
  xcrun simctl launch "$PAD" com.netspline.app > /dev/null; sleep 60
fi
run() { # test, more settings
  WHAT=$1; shift
  env TEST_RUNNER_PAD_OUT="$D" "$@" xcodebuild test-without-building -project "$HERE/Netspline.xcodeproj" -scheme Netspline -derivedDataPath "$HERE/build/dd" \
    -destination "platform=iOS Simulator,name=$PAD" $(for X in $WHAT; do echo "-only-testing:UITests/$X"; done) > "$D/log" 2>&1 || echo "$(echo $WHAT): not everything was found"
  grep -E 'error:|^PART|^WINDOW|^NO |^FILES' "$D/log" | cut -c1-220 | sort -u | head -60 || true
}
signin() { # kind of server
  "$HERE/test-server.sh" stop; "$HERE/test-server.sh" "$1"
  K="$HERE/build/server/data/Documents/Kinds"; mkdir -p "$K"
  for F in media/testdata/film.mkv media/testdata/h264-aac.mp4 media/testdata/cover.mp3 paper/testdata/plan.docx paper/testdata/costs.xlsx paper/testdata/readme.md paper/testdata/things.zip; do cp "$HERE/../internal/$F" "$K/"; done
  head -c 90000 /dev/urandom > "$K/Old backup.bin"
  python3 - "$K/Lease.pdf" <<'P'
import sys
o, at = [b'<</Type/Catalog/Pages 2 0 R>>', b'<</Type/Pages/Count 3/Kids[4 0 R 6 0 R 8 0 R]>>', b'<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>'], []
for n in range(3):
    s = b'BT /F1 22 Tf 72 720 Td (Lease, page %d) Tj /F1 12 Tf 0 -30 Td 16 TL ' % (n + 1) + b''.join(b'(%d. The rent is due on the first day of each month and is paid to the account named here.) Tj T* ' % i for i in range(1, 36)) + b'ET'
    o += [b'<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]/Resources<</Font<</F1 3 0 R>>>>/Contents %d 0 R>>' % (5 + 2 * n), b'<</Length %d>>stream\n%s\nendstream' % (len(s), s)]
b = b'%PDF-1.4\n'
for i, x in enumerate(o, 1):
    at.append(len(b)); b += b'%d 0 obj%s endobj\n' % (i, x)
x = len(b)
b += b'xref\n0 %d\n0000000000 65535 f \n' % (len(o) + 1) + b''.join(b'%010d 00000 n \n' % a for a in at) + b'trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF' % (len(o) + 1, x)
open(sys.argv[1], 'wb').write(b)
P
  xcrun simctl uninstall "$PAD" com.netspline.app || true
  xcrun simctl keychain "$PAD" add-root-cert "$HERE/build/server/cert.pem"
  run PhoneTests/test1SignIn
  grep -q "TEST EXECUTE SUCCEEDED" "$D/log" || { tail -30 "$D/log"; exit 1; }
}
look() { # light or dark or large or solid
  xcrun simctl ui "$PAD" appearance "$([ "$1" = dark ] && echo dark || echo light)"
  xcrun simctl ui "$PAD" content_size "$([ "$1" = large ] && echo accessibility-large || echo large)"
  xcrun simctl spawn "$PAD" defaults write com.apple.Accessibility EnhancedBackgroundContrastEnabled -bool "$([ "$1" = solid ] && echo YES || echo NO)"
}
for M in "$@"; do
  W=${M%%-*} L=${M#*-}
  case $L in dark|large|solid) ;; *) L=light ;; esac
  look "$L"
  case $W in
    welcome) xcrun simctl uninstall "$PAD" com.netspline.app || true; run PadTour/testWelcome TEST_RUNNER_PAD="$M"; continue ;;
    empty) signin both; run PadTour/testEmpty TEST_RUNNER_PAD="$M" TEST_RUNNER_PAD_WAY=portrait; "$HERE/test-server.sh" stop; rm -f "$D/in"; continue ;;
  esac
  [ -f "$D/in" ] || { signin scene; touch "$D/in"; }
  if [ $W = apple ]; then
    G=$(xcrun simctl get_app_container "$PAD" com.apple.DocumentsApp groups | awk '/LocalStorage/{print $2}')
    mkdir -p "$G/File Provider Storage/Canada 2026"; cp "$HERE/build/pictures/"* "$G/File Provider Storage/Canada 2026/"
    run PadTour/testApple TEST_RUNNER_PAD="$M" TEST_RUNNER_PAD_WAY="$([ "$L" = large ] && echo portrait || echo across)"
    continue
  fi
  "$HERE/knock.sh" > /dev/null & K=$!
  ALL=${PAD_ONLY:-Home Folder Many Documents ViewPhoto ViewFilm ViewSmallFilm ViewPDF ViewDocument ViewTable ViewText ViewArchive ViewSound ViewNothing EmptyFolder Share SystemShare Links Link Places Approve Activity AIs Deleted Settings $([ "$W" = window ] || echo Sidebar Wide Turned Resize) Search} # a narrow window has none
  T=$(for X in $ALL; do echo "PadTour/test$X"; done)
  H=$W; [ "$W" != window ] || { H=${PAD_WAY:-portrait}; for X in Shrink Beside; do run PadTour/test$X TEST_RUNNER_PAD="$M" TEST_RUNNER_PAD_WAY="$H"; [ $X = Beside ] || cp "$D/log" "$D/small"; done; }
  [ "$W" != window ] || grep -q '^WINDOW after (0.0, 0.0, [34]' "$D/small" || { echo "the window didn't get small"; exit 1; }
  run "$T" TEST_RUNNER_PAD="$M" TEST_RUNNER_PAD_WAY="$H"
  kill $K 2>/dev/null || true; wait $K || true
done
