#!/bin/sh
# Upgrading and going back: builds a released version and this one, and runs both on one
# state folder (upgrade_test.go). OLDER is the commit of the release; it must be fetched.
set -e
OLDER=${OLDER:-9422590}
cd "$(dirname "$0")/.."
D=$(mktemp -d)
trap 'rm -rf "$D"' EXIT
mkdir "$D/src"
git archive "$OLDER" | tar x -C "$D/src"
P=.; [ ! -d "$D/src/server" ] || P=./server # where the package was until it moved
(cd "$D/src" && CGO_ENABLED=0 go build -o "$D/older" $P)
CGO_ENABLED=0 go build -o "$D/newer" ./server
NETSPLINE_TEST_OLDER="$D/older" NETSPLINE_TEST_NEWER="$D/newer" go test -count=1 -timeout 5m -run '^TestUpgrade$' "$@" ./server
