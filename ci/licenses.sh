#!/bin/sh
# Collects the licenses of the Go modules inside the program in internal/product/licenses.txt.
# The file is built into the program, and "netspline licenses" prints it. Run it again after a
# change to go.mod.
#   ci/licenses.sh           writes the file
#   ci/licenses.sh --check   fails when the file isn't up to date
set -eu
export LC_ALL=C
cd "$(dirname "$0")/.."
OUT=internal/product/licenses.txt
T=$(mktemp); trap 'rm -f "$T" "$T.m"' EXIT
for os in linux windows darwin android; do for tags in tailscale,ts_omit_debug,ts_omit_peerapiserver nowiki applib,nowiki; do
  CGO_ENABLED=0 GOOS=$os GOARCH=arm64 go list -e -deps -tags "$tags" -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./server 2>/dev/null
done; done | sort -u | sed '/^$/d' > "$T.m"
{
  echo "This program contains the following software. Each part keeps its own license."
  while read -r path version dir; do
    printf '\n----------------------------------------------------------------\n%s %s\n' "$path" "$version"
    n=0
    for f in "$dir"/LICEN[SC]E* "$dir"/COPYING* "$dir"/NOTICE* "$dir"/PATENTS*; do
      [ -f "$f" ] || continue
      n=$((n + 1)); echo; tr -d '\r' < "$f" | sed 's/[[:space:]]*$//'
    done
    [ $n -gt 0 ] || { echo "no license found: $path" >&2; exit 1; }
  done < "$T.m"
} > "$T"
if [ "${1:-}" = --check ]; then
  cmp "$T" "$OUT" || { echo "Run ci/licenses.sh and commit $OUT" >&2; exit 1; }
else
  cp "$T" "$OUT"; chmod 644 "$OUT"
fi
