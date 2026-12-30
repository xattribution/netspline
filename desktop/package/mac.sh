#!/bin/sh
# Makes <Name>.app and <Name>.dmg: the app from ../../apple, which needs Xcode, around the
# programs in dist/mac (<name>-node, maybe <name>-tether). The name comes from ../main.go. Signs with MAC_IDENTITY ("Developer
# ID Application: …") and notarizes with MAC_NOTARY_PROFILE when they are set. Without
# them the app is only signed for this Mac, and others will refuse to open it.
# MAC_KEYCHAIN names the keychain that holds the notary profile, if not the usual one.
#   desktop/package/mac.sh 1.0.0 dist/mac
set -eu
V=$1
D=$2
HERE=$(cd "$(dirname "$0")" && pwd)
eval "$(sh "$HERE/names.sh")"
N=$APP_SLUG
APP="$D/$APP_NAME.app"
rm -rf "$APP" "$D/dmg" "$D/$APP_NAME.dmg"
mkdir -p "$D/dmg" "$HERE/../../apple/build"
cp "$D/$N-node" "$HERE/../../apple/build/$N-node"
# COPY_PHASE_STRIP: the program is stripped by Go already, and Xcode's strip refuses it
# Xcode doesn't open the package without this, though only the iPhone app has it inside
[ -f "$HERE/../../apple/NetsplineKit/Go/NetsplineGo.xcframework/Info.plist" ] || sh "$HERE/../../apple/build-go.sh" mac
DD=$(cd "$D" && pwd)/xcode
xcodebuild -quiet -project "$HERE/../../apple/$APP_NAME.xcodeproj" -scheme "$APP_NAME Mac" -configuration Release -destination 'generic/platform=macOS' \
  -derivedDataPath "$DD" ARCHS='arm64 x86_64' ONLY_ACTIVE_ARCH=NO MARKETING_VERSION="$V" CURRENT_PROJECT_VERSION="$V" CODE_SIGNING_ALLOWED=NO COPY_PHASE_STRIP=NO build
# Xcode tells macOS of what it built. This Mac would then start that unsigned extension instead of
# the one in an installed app, so it is moved and forgotten.
B="$DD/Build/Products/Release/$APP_NAME.app"
pluginkit -r "$B/Contents/PlugIns/NetsplineFiles.appex" 2> /dev/null || true
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -u "$B" 2> /dev/null || true
mv "$B" "$APP"
[ ! -f "$D/$N-tether" ] || cp "$D/$N-tether" "$APP/Contents/MacOS/"
[ "$(plutil -extract CFBundleIdentifier raw "$APP/Contents/Info.plist")" = "$APP_ID" ] || { echo "the app has another ID than desktop/main.go" >&2; exit 1; }
plutil -lint "$APP/Contents/Info.plist"
ID=${MAC_IDENTITY:--}
OPT="--timestamp --options runtime"
[ "$ID" != - ] || OPT=
# the location in Finder, first, because it is inside the app, and with rights of its own
X="$APP/Contents/PlugIns/NetsplineFiles.appex"
[ "$(plutil -extract CFBundleIdentifier raw "$X/Contents/Info.plist")" = "$APP_ID.files" ] || { echo "the extension has another ID than desktop/main.go" >&2; exit 1; }
codesign --force $OPT --sign "$ID" --entitlements "$HERE/../../apple/Info/Files.entitlements" "$X"
for f in $N-tether $N-node $APP_NAME; do
  [ ! -f "$APP/Contents/MacOS/$f" ] || codesign --force $OPT --sign "$ID" "$APP/Contents/MacOS/$f"
done
codesign --force $OPT --sign "$ID" "$APP"
codesign --verify --deep --strict "$APP"
if [ "$ID" != - ]; then # what the two ask of each other when they run (Team in Hand.swift), and what macOS and the notary ask
  sh "$HERE/mac-check.sh" "$APP" "$APP_ID"
  sh "$HERE/mac-check.sh" "$X" "$APP_ID.files"
fi
cp -R "$APP" "$D/dmg/"
ln -s /Applications "$D/dmg/Applications"
sh "$HERE/dmg.sh" "$APP_NAME" "$D/dmg" "$D/$APP_NAME.dmg"
rm -rf "$D/dmg"
if [ -n "${MAC_NOTARY_PROFILE:-}" ]; then
  codesign --force --timestamp --sign "$ID" "$D/$APP_NAME.dmg"
  xcrun notarytool submit "$D/$APP_NAME.dmg" --keychain-profile "$MAC_NOTARY_PROFILE" ${MAC_KEYCHAIN:+--keychain "$MAC_KEYCHAIN"} --wait
  xcrun stapler staple "$D/$APP_NAME.dmg"
  spctl --assess --type open --context context:primary-signature -v "$D/$APP_NAME.dmg" # what another Mac will say
fi
