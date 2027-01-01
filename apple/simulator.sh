#!/bin/sh
# The app on a simulator, used by PhoneTests, or by PadTests on an iPad, against a server on this
# Mac. Pictures of each step come to build/pictures-of-tests. Run build-go.sh sim first.
#   apple/simulator.sh ["iPhone 18 Pro"] [test name]
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
PHONE=${1:-iPhone 18 Pro}
case $PHONE in iPad*) TESTS=PadTests ;; *) TESTS=PhoneTests ;; esac
"$HERE/test-server.sh" both
trap '"$HERE/test-server.sh" stop' EXIT
xcrun simctl bootstatus "$PHONE" -b > /dev/null
xcrun simctl uninstall "$PHONE" com.netspline.app || true
xcrun simctl keychain "$PHONE" add-root-cert "$HERE/build/server/cert.pem"
R="$HERE/build/tests.xcresult"
rm -rf "$R" "$HERE/build/pictures-of-tests"
STATUS=0
# without the two about time and diagnostics, a test that fails can keep Xcode busy for half an hour
TEST_RUNNER_MAIL="$HERE/build/server/mail" TEST_RUNNER_DATA="$HERE/build/server/data" xcodebuild test -project "$HERE/Netspline.xcodeproj" -scheme Netspline -derivedDataPath "$HERE/build/dd" -resultBundlePath "$R" \
  -destination "platform=iOS Simulator,name=$PHONE" -collect-test-diagnostics never -test-timeouts-enabled YES -maximum-test-execution-time-allowance 600 -default-test-execution-time-allowance 600 -only-testing:"UITests/$TESTS${2:+/$2}" || STATUS=$?
xcrun xcresulttool export attachments --path "$R" --output-path "$HERE/build/pictures-of-tests" > /dev/null || true
exit $STATUS
