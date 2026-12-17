#!/usr/bin/env bash
#
# release-artifacts_test.sh — tests for scripts/release-artifacts.sh (BCKLG-1095), the logic of the
# publication jobs of .github/workflows/release.yml.
#
# Hermetic: a stub `gh` answers from fixture files and a stub `docker` stands for the registry, so there
# is no network and no credentials. What is under test is the promise of the publication: the files of a
# version are added to the release that `publish` made and no attached file is overwritten; a run that
# stopped half way is finished by the next one; a draft is published only when its checksums.txt agrees
# with its files; `latest` and `X.Y` never move back to an older version.

set -uo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
script="$here/release-artifacts.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

pass=0
fail=0
ok() {
  printf '  ✓ %s\n' "$1"
  pass=$((pass + 1))
}
bad() {
  printf '  ✗ %s\n     %s\n' "$1" "$2"
  fail=$((fail + 1))
}
check() { # a check passes only when the script exists: a negative assertion proves nothing without it
  if [ -f "$script" ] && [ "$2" -eq 0 ]; then ok "$1"; else bad "$1" "${3:-}"; fi
}

bin="$tmp/bin"
mkdir -p "$bin"
cat >"$bin/gh" <<'EOF'
#!/usr/bin/env bash
echo "gh $*" >>"$FIX/log"
case "$1 $2" in
  "release view") [ -f "$FIX/release.json" ] && cat "$FIX/release.json" || { echo "release not found" >&2; exit 1; } ;;
  "release list") cat "$FIX/list.json" ;;
  "release download") cat "$FIX/checksums.remote" ;;
  "release upload")
    for a in "$@"; do [ "${a##*/}" != checksums.txt ] || cp "$a" "$FIX/checksums.sent"; done
    [ ! -f "$FIX/upload.fails" ] || exit 1
    ;;
  "release create")
    # what the release is made with, for the checks of its notes
    while [ $# -gt 0 ]; do
      [ "$1" != --notes-file ] || cp "$2" "$FIX/notes.out"
      shift
    done
    ;;
  "release edit" | "release delete-asset") : ;;
  *) exit 64 ;;
esac
EOF
# git-cliff writes the notes it was asked for, or fails when $FIX/cliff.fails exists
cat >"$bin/git-cliff" <<'EOF'
#!/usr/bin/env bash
echo "git-cliff $*" >>"$FIX/log"
echo "${GITHUB_TOKEN-unset}" >"$FIX/cliff.token"
[ ! -f "$FIX/cliff.fails" ] || exit 1
# a revision range has two dots: a bare tag name is read as a commit id and refused, as git-cliff does
case "${*: -1}" in v[0-9]*) [[ "${*: -1}" == *..* ]] || exit 1 ;; esac
while [ $# -gt 0 ]; do
  [ "$1" != -o ] || echo "notes by cliff" >"$2"
  shift
done
EOF
cat >"$bin/docker" <<'EOF'
#!/usr/bin/env bash
echo "docker $*" >>"$FIX/log"
case "$1 $2 $3" in
  "buildx imagetools inspect")
    if [ -f "$FIX/registry.down" ]; then echo "ERROR: unexpected status: 503 Service Unavailable" >&2; exit 1; fi
    grep -qxF "$4" "$FIX/images" || { echo "ERROR: docker.io/$4: not found" >&2; exit 1; }
    ;;
  "buildx imagetools create") : ;;
  *) exit 64 ;;
esac
EOF
chmod +x "$bin/gh" "$bin/docker" "$bin/git-cliff"

files=(galaxio_1.3.0_darwin_arm64.tar.gz galaxio_1.3.0_linux_amd64.tar.gz galaxio_1.3.0_windows_amd64.zip)

n=0
new_case() { # sets $FIX: no release, no published release, no image
  n=$((n + 1))
  export FIX="$tmp/case$n"
  mkdir -p "$FIX"
  : >"$FIX/log"
  : >"$FIX/images"
  : >"$FIX/checksums.remote"
  published
}
zero="$(printf '%064d' 0)"
release() { # isDraft, then the assets: name, name=<sha256 hex>, or name! for an upload that never finished
  local draft="$1"
  shift
  jq -n --argjson draft "$draft" --arg zero "$zero" '{isDraft: $draft, assets: [$ARGS.positional[]
    | if endswith("!") then {name: rtrimstr("!"), state: "starter", digest: ""}
      else split("=") | {name: .[0], state: "uploaded", digest: ("sha256:" + (.[1] // $zero))} end]}' \
    --args "$@" >"$FIX/release.json"
}
published() { # the tags of the published releases
  jq -n '[$ARGS.positional[] | {tagName: .}]' --args "$@" >"$FIX/list.json"
}
remote_checksums() { for f in "$@"; do printf '%064d  %s\n' 0 "$f"; done >"$FIX/checksums.remote"; }
dist() { # sets $d: a directory as goreleaser leaves it
  d="$FIX/dist"
  mkdir -p "$d"
  local f
  for f in "${files[@]}"; do printf '%s' "$f" >"$d/$f"; done
  (cd "$d" && shasum -a 256 "${files[@]}" >checksums.txt)
}
run() { # sets $out, $rc and $outputs (what the step would export)
  : >"$FIX/output"
  out="$(cd "${WORKDIR:-.}" && PATH="$bin:$PATH" GITHUB_OUTPUT="$FIX/output" GH_REPO=galax-io/galaxio-cli GH_TOKEN=run-token bash "$script" "$@" 2>&1)"
  rc=$?
  outputs="$(cat "$FIX/output")"
}
log() { cat "$FIX/log"; }
logged() { grep -qF -- "$1" "$FIX/log"; }
wrote() { grep -qE 'gh release (upload|edit|delete-asset)|imagetools create' "$FIX/log"; }
uploads() { grep 'release upload' "$FIX/log" || true; }
sum_of() { shasum -a 256 "$d/$1" | cut -d' ' -f1; }
sent() { awk -v f="$1" '$2 == f { print $1 }' "$FIX/checksums.sent" 2>/dev/null; }

echo "release-artifacts.sh"

# the input is checked before anything is asked
new_case
run assets 'v1.3.0;x'
check "a tag that is not vX.Y.Z is refused, nothing is asked" "$([ "$rc" -eq 2 ] && [ ! -s "$FIX/log" ] && echo 0 || echo 1)" "rc=$rc out=$out"
run nonsense v1.3.0
check "an unknown command is refused" "$([ "$rc" -eq 2 ] && echo 0 || echo 1)" "rc=$rc out=$out"

# assets — the release is the one publish made; the files are built only when they are missing
new_case
run assets v1.3.0
check "assets: without a GitHub Release nothing is built" "$([ "$rc" -eq 1 ] && ! grep -q 'build=' <<<"$outputs" && echo 0 || echo 1)" "rc=$rc out=$out"
new_case
release true
run assets v1.3.0
check "assets: an empty draft is built" "$([ "$rc" -eq 0 ] && [ "$outputs" = "build=true" ] && echo 0 || echo 1)" "rc=$rc out=$out outputs=$outputs"
new_case
release false
run assets v1.3.0
check "assets: a published release without files is built" "$([ "$rc" -eq 0 ] && [ "$outputs" = "build=true" ] && echo 0 || echo 1)" "rc=$rc out=$out outputs=$outputs"
new_case
release false "${files[@]}" checksums.txt
remote_checksums "${files[@]}"
run assets v1.3.0
check "assets: a release with every file of its checksums is left alone" "$([ "$rc" -eq 0 ] && [ "$outputs" = "build=false" ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out outputs=$outputs"
new_case
release false "${files[0]}"
run assets v1.3.0
check "assets: a release with some files and no checksums.txt is built, to finish it" "$([ "$rc" -eq 0 ] && [ "$outputs" = "build=true" ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out outputs=$outputs"
new_case
release false "${files[0]}" checksums.txt
remote_checksums "${files[@]}"
run assets v1.3.0
check "assets: a checksums.txt that names a file the release has not is refused" "$([ "$rc" -eq 1 ] && ! grep -q 'build=' <<<"$outputs" && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out"
new_case
release false "${files[0]}" "${files[1]}" "${files[2]}=$(printf '%064d' 1)" checksums.txt
remote_checksums "${files[@]}"
run assets v1.3.0
check "assets: a file that differs from the attached checksums.txt is refused" "$([ "$rc" -eq 1 ] && ! grep -q 'build=' <<<"$outputs" && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out"
new_case
release false "${files[@]}" 'checksums.txt!'
run assets v1.3.0
check "assets: a checksums.txt whose upload never finished does not count" "$([ "$rc" -eq 0 ] && [ "$outputs" = "build=true" ] && echo 0 || echo 1)" "rc=$rc out=$out outputs=$outputs"

# upload — the archives first, checksums.txt last: its presence says the set is whole. Nothing attached is
# replaced; checksums.txt records the files the release actually has.
new_case
release false
dist
run upload v1.3.0 "$d"
check "upload: the archives go first, checksums.txt last" "$([ "$rc" -eq 0 ] && [ "$(uploads | wc -l | tr -d ' ')" -eq 2 ] && uploads | head -1 | grep -qF "${files[2]}" && ! uploads | head -1 | grep -qF checksums.txt && uploads | tail -1 | grep -qF checksums.txt && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
check "upload: checksums.txt of a first run is that of the build" "$(cmp -s "$d/checksums.txt" "$FIX/checksums.sent" && echo 0 || echo 1)" "$(cat "$FIX/checksums.sent" 2>&1)"
check "upload: nothing is overwritten, the title, notes and latest are not touched" "$(! logged --clobber && ! logged 'release edit' && ! logged delete-asset && echo 0 || echo 1)" "$(log)"
new_case
dist
other="$(printf '%064d' 7)"
release false "${files[0]}=$other"
run upload v1.3.0 "$d"
check "upload: after a run that stopped half way only the missing files go" "$([ "$rc" -eq 0 ] && ! uploads | grep -qF "${files[0]}" && uploads | head -1 | grep -qF "${files[1]}" && uploads | head -1 | grep -qF "${files[2]}" && ! logged --clobber && ! logged delete-asset && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
check "upload: checksums.txt records the attached file as it is, the new ones as built" "$([ "$(sent "${files[0]}")" = "$other" ] && [ "$(sent "${files[1]}")" = "$(sum_of "${files[1]}")" ] && [ "$(wc -l <"$FIX/checksums.sent" | tr -d ' ')" -eq 3 ] && echo 0 || echo 1)" "$(cat "$FIX/checksums.sent" 2>&1)"
new_case
dist
release false "${files[0]}=$(sum_of "${files[0]}")" "${files[1]}=$(sum_of "${files[1]}")" "${files[2]}=$(sum_of "${files[2]}")"
run upload v1.3.0 "$d"
check "upload: with every archive attached only checksums.txt goes" "$([ "$rc" -eq 0 ] && [ "$(uploads | wc -l | tr -d ' ')" -eq 1 ] && uploads | grep -qF checksums.txt && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
new_case
dist
release true "${files[0]}!"
run upload v1.3.0 "$d"
check "upload: what is left of an upload that never finished is removed and sent again" "$([ "$rc" -eq 0 ] && logged "release delete-asset v1.3.0 ${files[0]} --yes" && uploads | head -1 | grep -qF "${files[0]}" && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
new_case
release false "${files[@]}" checksums.txt
dist
run upload v1.3.0 "$d"
check "upload: a release that has a checksums.txt takes nothing" "$([ "$rc" -eq 1 ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
new_case
dist
release false "${files[0]}="
run upload v1.3.0 "$d"
check "upload: an attached file whose digest is unknown stops the upload" "$([ "$rc" -eq 1 ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
new_case
release true
dist
rm "$d/${files[1]}"
run upload v1.3.0 "$d"
check "upload: a file checksums.txt names is missing, nothing is uploaded" "$([ "$rc" -eq 1 ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out"
new_case
release true
dist
printf 'other' >"$d/${files[1]}"
run upload v1.3.0 "$d"
check "upload: a file that differs from its checksum, nothing is uploaded" "$([ "$rc" -eq 1 ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out"
new_case
release true
dist
run upload v1.4.0 "$d"
check "upload: files of another version are refused" "$([ "$rc" -eq 1 ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out"
new_case
release true
dist
: >"$FIX/upload.fails"
run upload v1.3.0 "$d"
check "upload: a failed upload is a failure, checksums.txt is not sent" "$([ "$rc" -eq 1 ] && [ "$(uploads | wc -l | tr -d ' ')" -eq 1 ] && echo 0 || echo 1)" "rc=$rc out=$out $(log)"

# publish — a draft is published only with all its files; latest never moves back
new_case
release true "${files[@]}" checksums.txt
remote_checksums "${files[@]}"
published v1.2.0 v1.9.0-rc.1
run publish v1.3.0
check "publish: a complete draft of the highest version is published as latest" "$([ "$rc" -eq 0 ] && logged 'release edit v1.3.0 --draft=false --latest=true' && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
new_case
release true "${files[@]}" checksums.txt
remote_checksums "${files[@]}"
published v1.2.0 v1.10.0
run publish v1.3.0
check "publish: a draft older than a published version is not latest (1.10 is above 1.3)" "$([ "$rc" -eq 0 ] && logged 'release edit v1.3.0 --draft=false --latest=false' && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
new_case
release true "${files[0]}" checksums.txt
remote_checksums "${files[@]}"
run publish v1.3.0
check "publish: a draft without all its files stays a draft" "$([ "$rc" -eq 1 ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out"
new_case
release true "${files[0]}=$(printf '%064d' 1)" "${files[1]}" "${files[2]}" checksums.txt
remote_checksums "${files[@]}"
run publish v1.3.0
check "publish: a draft whose files differ from checksums.txt stays a draft" "$([ "$rc" -eq 1 ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out"
new_case
release false "${files[@]}" checksums.txt
remote_checksums "${files[@]}"
run publish v1.3.0
check "publish: a published release is not edited" "$([ "$rc" -eq 0 ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out $(log)"

# image — X.Y.Z is pushed once; X.Y and latest move only to the highest published version
repo=galaxioteam/galaxio
tags_of_output() { sed -n '/^tags<<EOF$/,/^EOF$/p' <<<"$outputs" | sed '1d;$d' | tr '\n' ' '; }
new_case
published v1.2.0 v1.3.0
run image v1.3.0 "$repo"
check "image: the highest version is pushed as X.Y.Z, X.Y and latest" "$([ "$rc" -eq 0 ] && grep -qx 'push=true' <<<"$outputs" && [ "$(tags_of_output)" = "$repo:1.3.0 $repo:1.3 $repo:latest " ] && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out outputs=$outputs"
new_case
published v1.3.0 v1.4.0
run image v1.3.0 "$repo"
check "image: an older minor keeps latest where it is" "$([ "$rc" -eq 0 ] && [ "$(tags_of_output)" = "$repo:1.3.0 $repo:1.3 " ] && echo 0 || echo 1)" "rc=$rc outputs=$outputs"
new_case
published v1.3.0 v1.3.1
run image v1.3.0 "$repo"
check "image: an older patch moves neither X.Y nor latest" "$([ "$rc" -eq 0 ] && [ "$(tags_of_output)" = "$repo:1.3.0 " ] && echo 0 || echo 1)" "rc=$rc outputs=$outputs"
new_case
published v1.3.0
printf '%s\n' "$repo:1.3.0" >"$FIX/images"
run image v1.3.0 "$repo"
check "image: a pushed X.Y.Z is not built again; X.Y and latest are pointed at it" "$([ "$rc" -eq 0 ] && grep -qx 'push=false' <<<"$outputs" && logged "imagetools create --tag $repo:1.3 --tag $repo:latest $repo:1.3.0" && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
new_case
published v1.3.0 v1.3.1
printf '%s\n' "$repo:1.3.0" >"$FIX/images"
run image v1.3.0 "$repo"
check "image: a pushed older patch changes nothing" "$([ "$rc" -eq 0 ] && grep -qx 'push=false' <<<"$outputs" && ! wrote && echo 0 || echo 1)" "rc=$rc out=$out $(log)"
new_case
published v1.3.0
: >"$FIX/registry.down"
run image v1.3.0 "$repo"
check "image: a registry that does not answer is not read as «no image»" "$([ "$rc" -eq 1 ] && ! grep -q 'push=' <<<"$outputs" && echo 0 || echo 1)" "rc=$rc out=$out outputs=$outputs"
new_case
published v1.2.0
run image v1.3.0 "$repo"
check "image: a version whose release is not published gets no image" "$([ "$rc" -eq 1 ] && ! grep -q 'push=' <<<"$outputs" && echo 0 || echo 1)" "rc=$rc out=$out outputs=$outputs"

# BCKLG-1297 — the GitHub Release of a pushed tag is made here, as a draft, with git-cliff's notes of the
# commits since the previous version; a release that exists is left alone, so a rerun finishes the work.
src="$tmp/src"
mkdir -p "$src"
(
  cd "$src" && git init -q . && git config user.email t@example.org && git config user.name t
  git commit -q --allow-empty -m "feat: one" && git tag v1.2.0
  git commit -q --allow-empty -m "feat: a candidate" && git tag v1.3.0-rc1
  git commit -q --allow-empty -m "fix: two" && git tag v1.3.0
  echo '[git]' >cliff.toml
)
nocliff="$tmp/nocliff"
mkdir -p "$nocliff"
(
  cd "$nocliff" && git init -q . && git config user.email t@example.org && git config user.name t
  git commit -q --allow-empty -m "feat: one" && git tag v1.3.0
)
new_case
WORKDIR="$src" run release v1.3.0
check "release: a tag without a GitHub Release gets a draft, tied to the tag, titled by it" "$([ "$rc" -eq 0 ] && grep -qE '^gh release create v1.3.0 .*--draft' "$FIX/log" && grep -q -- '--verify-tag' "$FIX/log" && grep -q -- '--title v1.3.0' "$FIX/log" && echo 0 || echo 1)" "rc=$rc out=$out log=$(log)"
check "release: its notes are git-cliff's, of the commits since the previous version, from the history only" "$(grep -qE '^git-cliff --config cliff.toml --tag v1.3.0 --strip header -o .* v1.2.0\.\.v1.3.0$' "$FIX/log" && grep -q -- '--notes-file' "$FIX/log" && ! grep -q -- '--generate-notes' "$FIX/log" && echo 0 || echo 1)" "$(log)"
check "release: git-cliff asks the API with the token of the run, which is the one the step is given" "$(grep -qx 'run-token' "$FIX/cliff.token" && echo 0 || echo 1)" "token=$(cat "$FIX/cliff.token" 2>/dev/null)"
check "release: its notes end with a link to the diff from the previous version, as the repository says it" "$(grep -qF '[Full diff v1.2.0…v1.3.0](https://github.com/galax-io/galaxio-cli/compare/v1.2.0...v1.3.0)' "$FIX/notes.out" && echo 0 || echo 1)" "notes=$(cat "$FIX/notes.out" 2>/dev/null)"
new_case
release true
WORKDIR="$src" run release v1.3.0
check "release: a draft that exists is left alone" "$([ "$rc" -eq 0 ] && ! grep -q 'release create' "$FIX/log" && ! grep -q '^git-cliff' "$FIX/log" && echo 0 || echo 1)" "rc=$rc out=$out log=$(log)"
new_case
release false files
WORKDIR="$src" run release v1.3.0
check "release: a published release is left alone" "$([ "$rc" -eq 0 ] && ! grep -q 'release create' "$FIX/log" && echo 0 || echo 1)" "rc=$rc out=$out log=$(log)"
new_case
: >"$FIX/cliff.fails"
WORKDIR="$src" run release v1.3.0
check "release: when git-cliff fails no release is made" "$([ "$rc" -eq 1 ] && ! grep -q 'release create' "$FIX/log" && echo 0 || echo 1)" "rc=$rc out=$out log=$(log)"
first="$tmp/first"
mkdir -p "$first"
(
  cd "$first" && git init -q . && git config user.email t@example.org && git config user.name t
  git commit -q --allow-empty -m "feat: one" && git tag v1.0.0
  echo '[git]' >cliff.toml
)
new_case
WORKDIR="$first" run release v1.0.0
check "release: the first version has no previous one: git-cliff gets no range and the release is made" "$([ "$rc" -eq 0 ] && grep -qE '^git-cliff --config cliff.toml --tag v1.0.0 --strip header -o [^ ]+$' "$FIX/log" && grep -q 'release create v1.0.0' "$FIX/log" && echo 0 || echo 1)" "rc=$rc out=$out log=$(log)"
check "release: the notes of the first version have no link to a diff" "$(grep -q 'compare/' "$FIX/notes.out" && echo 1 || echo 0)" "notes=$(cat "$FIX/notes.out" 2>/dev/null)"
new_case
WORKDIR="$nocliff" run release v1.3.0
check "release: without cliff.toml GitHub generates the notes and git-cliff is not asked" "$([ "$rc" -eq 0 ] && grep -qE '^gh release create v1.3.0 .*--generate-notes' "$FIX/log" && ! grep -q '^git-cliff' "$FIX/log" && echo 0 || echo 1)" "rc=$rc out=$out log=$(log)"
unset WORKDIR

printf '\n%d passed, %d failed\n' "$pass" "$fail"
[ "$fail" -eq 0 ]
