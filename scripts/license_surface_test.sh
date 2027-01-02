#!/usr/bin/env bash

set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
EXPECTED_LICENSE_SHA256=8177f97513213526df2cf6184d8ff986c675afb514d4e68a404010521b880643
EXPECTED_GPL3_SHA256=3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986

sha256_of() {
  [ -f "$1" ] || return 0
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

archive_files=$(awk '
  /^[^ #]/ { in_archives = ($0 == "archives:"); in_files = 0 }
  in_archives && $0 == "    files:" { in_files = 1; next }
  in_files && sub(/^      - /, "") { print; next }
  { in_files = 0 }
' "$ROOT/.goreleaser.yaml")

image_stage=$(awk '/^FROM / { stage = "" } { stage = stage $0 "\n" } END { printf "%s", stage }' "$ROOT/Dockerfile")

failures=0

check() {
  local description=$1
  shift
  if "$@"; then
    printf '  PASS %s\n' "$description"
  else
    printf '  FAIL %s\n' "$description" >&2
    failures=$((failures + 1))
  fi
}

check 'LICENSE is the canonical GNU GPL Version 2 text' \
  test "$(sha256_of "$ROOT/LICENSE")" = "$EXPECTED_LICENSE_SHA256"
check 'licenses/GPL-3.0.txt is the canonical GNU GPL Version 3 text' \
  test "$(sha256_of "$ROOT/licenses/GPL-3.0.txt")" = "$EXPECTED_GPL3_SHA256"
for file in LICENSE licenses/GPL-3.0.txt; do
  check "release archives carry $file" grep -qxF "$file" <<<"$archive_files"
done
check 'Docker image carries both licence texts' \
  grep -qxF 'COPY LICENSE licenses/GPL-3.0.txt /usr/share/licenses/galaxio-cli/' <<<"$image_stage"
check 'README declares GPL-2.0-or-later' \
  grep -Fq '`GPL-2.0-or-later`' "$ROOT/README.md"
check 'Docker image declares GPL-2.0-or-later' \
  grep -Fq 'org.opencontainers.image.licenses="GPL-2.0-or-later"' "$ROOT/Dockerfile"

printf '%s licence-surface checks failed\n' "$failures"
test "$failures" -eq 0
