#!/bin/bash
# Starts a server for the device tests, reachable from the Android
# emulator at 10.0.2.2, with a small library and an admin signed in (cookies).
set -euo pipefail
W="${RUNNER_TEMP:-/tmp}/netspline-ci"
rm -rf "$W" && mkdir -p "$W/lib/DOCS" "$W/lib/PHOTOS" "$W/state" "$W/drop"
echo "hello from the NAS" > "$W/lib/DOCS/hello.txt"
for d in media picture paper; do mkdir -p "$W/lib/PHOTOS/See/$d"; cp "internal/$d/testdata/"* "$W/lib/PHOTOS/See/$d/"; done # for SeeTest
node ci/view/hard.mjs "$W/lib/PHOTOS/See/hard"
go build -o "$W/server" ./server
NETSPLINE_DATA="$W/lib" NETSPLINE_STATE="$W/state" NETSPLINE_DROP="$W/drop" NETSPLINE_ADDR=":47823" NETSPLINE_PUBLIC_ADDR=":47824" \
  nohup "$W/server" > "$W/server.log" 2>&1 &
for _ in $(seq 1 30); do curl -skf https://127.0.0.1:47823/healthz > /dev/null && break; sleep 1; done
C=(curl -skf -c "$W/cookies" -b "$W/cookies" -H "X-Netspline: 1" -H "Content-Type: application/json")
"${C[@]}" -X POST https://127.0.0.1:47823/api/setup -d '{"user":"admin","password":"longenough1","roots":["DOCS","PHOTOS"]}' > /dev/null
"${C[@]}" -X PUT https://127.0.0.1:47823/api/settings -d '{"lan_url":"https://10.0.2.2:47823","public_url":"https://10.0.2.2:47824"}' > /dev/null
echo "NETSPLINE_CI=$W" >> "${GITHUB_ENV:-/dev/null}"
echo "The server is up in $W"
