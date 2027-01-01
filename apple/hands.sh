#!/bin/sh
# Pointer, keyboard and dragging on an iPad (HandsTests), with pictures in build/pad/<simulator>, or $PAD_OUT.
#   apple/hands.sh "iPad Pro 11-inch (M5)" across portrait across-dark
# WithFiles and WithPhotos need the room of a 13-inch one. PAD_ONLY=Edge drags a folder to the edge of the screen for a new window. That fails on a simulator, where the app is never asked for one, so it isn't among those that run by themselves. PAD_ONLY="Band Menus" does only these tests. Run build-go.sh sim and xcodebuild build-for-testing first.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
PAD=$1; shift
D=${PAD_OUT:-$HERE/build/pad/$PAD}
mkdir -p "$D"
"$HERE/test-server.sh" both
trap '"$HERE/test-server.sh" stop' EXIT
xcrun simctl bootstatus "$PAD" -b > /dev/null
xcrun simctl uninstall "$PAD" com.netspline.app || true
xcrun simctl keychain "$PAD" add-root-cert "$HERE/build/server/cert.pem"
BAD=0
FILES=$(xcrun simctl get_app_container "$PAD" com.apple.DocumentsApp groups | awk '/LocalStorage/{print $2}')
mkdir -p "$FILES/File Provider Storage"
run() { # tests, more settings
  WHAT=$1; shift
  BAD=0
  again "$@"
  if grep -q "preparing to run tests" "$D/log"; then BAD=0; again "$@"; fi # a slow Mac doesn't always start them
  grep -E "error:|^WINDOWS|Test Case.*(passed|failed)" "$D/log" | cut -c1-400 | sort -u || true
}
again() {
  env TEST_RUNNER_PAD_OUT="$D" TEST_RUNNER_DATA="$HERE/build/server/data" TEST_RUNNER_FILES="$FILES/File Provider Storage" "$@" xcodebuild test-without-building -project "$HERE/Netspline.xcodeproj" -scheme Netspline -derivedDataPath "$HERE/build/dd" \
    -destination "platform=iOS Simulator,name=$PAD" -collect-test-diagnostics never -test-timeouts-enabled YES -maximum-test-execution-time-allowance 600 -default-test-execution-time-allowance 600 ${PAD_MORE:-} $(for X in $WHAT; do echo "-only-testing:UITests/$X"; done) > "$D/log" 2>&1 || BAD=1
}
run PhoneTests/test1SignIn
[ $BAD = 0 ] || { tail -30 "$D/log"; exit 1; }
ALL=0
for M in "$@"; do
  case $M in *-dark) L=dark ;; *) L=light ;; esac
  xcrun simctl ui "$PAD" appearance $L
  run "$(for X in ${PAD_ONLY:-ClicksInTheList ClicksOnIcons ClickShowsIt Band KeysInTheList KeysOnIcons DragIntoAFolderInTheList DragIntoAFolderOnIcons DragToADevice TwoFingers StayOverAFolder Window ComesBack Menus WithFiles WithPhotos}; do echo "HandsTests/test$X"; done)" TEST_RUNNER_PAD="$M" TEST_RUNNER_PAD_WAY="${M%%-*}"
  [ $BAD = 0 ] || ALL=1
done
exit $ALL
