#!/bin/sh
# Whether a signed app or extension can work on a Mac with System Integrity Protection on: it is
# signed by a team with this identifier, has the hardened runtime, and claims no right that
# needs a provisioning profile. Those begin with com.apple.developer or are for the keychain.
#   desktop/package/mac-check.sh Netspline.app com.netspline.desktop
set -eu
SAID=$(codesign -dvv "$1" 2>&1)
TEAM=$(echo "$SAID" | sed -n 's/^TeamIdentifier=//p')
case "$TEAM" in "" | "not set") echo "$1 isn't signed by a team" >&2; exit 1;; esac
codesign --verify --strict -R="=anchor apple generic and certificate leaf[subject.OU] = \"$TEAM\" and identifier \"$2\"" "$1"
echo "$SAID" | grep -q 'flags=.*runtime' || { echo "$1 has no hardened runtime" >&2; exit 1; }
HAS=$(codesign -d --entitlements - --xml "$1" 2>/dev/null)
if echo "$HAS" | grep -qE 'com\.apple\.developer\.|keychain-access-groups|application-identifier|get-task-allow|<string>group\.'; then
  echo "$1 claims a right that needs a provisioning profile, or that the notary refuses" >&2; exit 1
fi
case "$2" in *.files) echo "$HAS" | grep -q com.apple.security.app-sandbox || { echo "macOS doesn't load an extension without the sandbox" >&2; exit 1; };; esac
