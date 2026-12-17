#!/usr/bin/env bash

set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
CI="$ROOT/.github/workflows/ci.yml"
RELEASE="$ROOT/.github/workflows/release.yml"
IMAGE="$ROOT/.github/actions/docker-build-validate/action.yml"

pass=0
fail=0

check() {
  local description=$1
  shift
  if "$@"; then
    printf '  PASS %s\n' "$description"
    pass=$((pass + 1))
  else
    printf '  FAIL %s\n' "$description" >&2
    fail=$((fail + 1))
  fi
}

contains() {
  local file=$1
  local pattern=$2
  grep -Eq "$pattern" "$file"
}

lacks() {
  local file=$1
  local pattern=$2
  ! grep -Eq "$pattern" "$file"
}

job_needs() {
  local file=$1
  local job=$2
  local required=$3
  awk -v job="$job" -v required="$required" '
    $0 == "  " job ":" { in_job = 1; next }
    in_job && /^  [[:alnum:]-]+:$/ { exit }
    in_job && $0 == "      - " required { found = 1 }
    END { exit !found }
  ' "$file"
}

job_has() {
  local file=$1
  local job=$2
  local pattern=$3
  awk -v job="$job" '
    $0 == "  " job ":" { in_job = 1; next }
    in_job && /^  [[:alnum:]-]+:$/ { exit }
    in_job { print }
  ' "$file" | grep -Eq -- "$pattern"
}

# Every step of the file that uses the action sets the input to false; a file without such a step fails.
turns_off() {
  local file=$1
  local action=$2
  local input=$3
  awk -v action="uses: $action@" -v off="$input: false" '
    function close_step() { if (used) { steps++; if (!set) bad = 1 } used = 0; set = 0 }
    /^ *- / { close_step() }
    index($0, action) { used = 1 }
    { line = $0; sub(/^ +/, "", line); if (line == off) set = 1 }
    END { close_step(); exit !(steps && !bad) }
  ' "$file"
}

check 'CI does not create releases' lacks "$CI" 'goreleaser|git tag|git push origin.*refs/tags|^[[:space:]]*release:'
check 'release workflow exists' test -f "$RELEASE"
# BCKLG-1297: a pushed version tag starts the publication; nothing else makes a release or a tag.
check 'a pushed version tag starts the release workflow' contains "$RELEASE" "^    tags: \\['v\\[0-9\\]\\*\\.\\[0-9\\]\\*\\.\\[0-9\\]\\*'\\]$"
check 'release workflow can be started for an existing tag' contains "$RELEASE" '^  workflow_dispatch:'
check 'release workflow is not called by another workflow' lacks "$RELEASE" '^  workflow_call:'
check 'the tag comes from the input or from the pushed ref' contains "$RELEASE" 'inputs\.tag \|\| github\.ref_name'
check 'release-build and the phase script are gone' test ! -e "$ROOT/.github/workflows/release-build.yml" -a ! -e "$ROOT/scripts/release-phase.sh" -a ! -e "$ROOT/scripts/release-phase_test.sh"
check 'the release is made by the tested script' job_has "$RELEASE" make-release 'release-artifacts\.sh" release'
check 'the release is made with the right to write it' job_has "$RELEASE" make-release '^      contents: write$'
check 'the release job reads pull requests, which git-cliff asks the API for' job_has "$RELEASE" make-release '^      pull-requests: read$'
check 'the release is made after the guard' job_needs "$RELEASE" make-release guard
check 'git-cliff is pinned and checksum-verified' contains "$RELEASE" 'GIT_CLIFF_SHA512'
check 'release files wait for the release' job_needs "$RELEASE" publish-assets make-release
# Two versions published at once could each take itself for the latest: one publication at a time.
check 'publications of different versions do not run at once' contains "$RELEASE" '^  group: release-artifacts$'
check 'the release branch is compared as text, not as a pattern' contains "$RELEASE" 'grep -qxF "\$release_branch"'
check 'release workflow asks for no permission its caller does not grant' lacks "$RELEASE" '^[[:space:]]+(issues|packages|id-token|actions|checks|deployments):'
check 'release does not require a version-named milestone' lacks "$RELEASE" 'check-linkage\.sh --for-tag'
check 'release verifies the tagged source' contains "$RELEASE" 'go test -race -coverprofile=coverage\.out ./\.\.\.'
check 'release verifies integration tests' contains "$RELEASE" 'go test -tags=integration -race -count=1 ./\.\.\.'
# BCKLG-1301: the cache of main is written by other workflows, so nothing published is built from it. These
# actions use it unless told not to.
check 'release has no access to the cache' contains "$RELEASE" '^cache-mode: none$'
check 'release restores and saves no cache' lacks "$RELEASE" 'actions/cache|cache-(from|to):|cache: (true|.?(sbt|gradle|maven))|type=gha'
check 'release sets up Go without the cache' turns_off "$RELEASE" actions/setup-go cache
check 'release sets up QEMU without the cache' turns_off "$RELEASE" docker/setup-qemu-action cache-image
check 'release sets up Buildx without the cache' turns_off "$RELEASE" docker/setup-buildx-action cache-binary
check 'the image check sets up Buildx without the cache' turns_off "$IMAGE" docker/setup-buildx-action cache-binary
check 'release builds with goreleaser, which edits no release' job_has "$RELEASE" publish-assets 'args: release --clean --skip=publish$'
check 'goreleaser stays on its second major version' job_has "$RELEASE" publish-assets "^          version: ['\"]~> v2['\"]$"
check 'release files wait for the guards' job_needs "$RELEASE" publish-assets docker-image
check 'release files are uploaded by the tested script' job_has "$RELEASE" publish-assets 'release-artifacts\.sh" upload'
check 'the draft is published after the upload' job_has "$RELEASE" publish-assets 'release-artifacts\.sh" publish'
check 'the image tags come from the tested script' job_has "$RELEASE" publish-image 'release-artifacts\.sh" image'
check 'release publishes the Docker image after the GitHub release' contains "$RELEASE" 'docker/login-action'
check 'Docker publication waits for the GitHub Release' job_needs "$RELEASE" publish-image publish-assets

printf '%s passed, %s failed\n' "$pass" "$fail"
[ "$fail" -eq 0 ]
