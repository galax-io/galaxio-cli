#!/usr/bin/env bash
#
# release-artifacts.sh — what .github/workflows/release.yml writes for a version (BCKLG-1095, BCKLG-1297): its
# GitHub Release, the files of it, the publication of its draft and the tags of its Docker image. A pushed
# tag starts the workflow; nothing else makes a tag or a release here.
#
#   release <tag>               the GitHub Release of the tag as a draft, when it has none: git-cliff's notes of
#                               the commits since the previous version (GitHub's generated ones without a
#                               cliff.toml); a release that exists is left alone
#   assets  <tag>               whether the files have to be built: writes build=true|false
#   upload  <tag> <dist>        the files of <dist>/checksums.txt the release does not have, then a
#                               checksums.txt of the files it has; an attached file is never replaced
#   publish <tag>               a draft whose checksums.txt agrees with its files is published; `latest`
#                               only for the highest version
#   image   <tag> <repository>  an X.Y.Z that is in the registry is not built again: X.Y and latest are
#                               pointed at it and push=false is written; otherwise push=true and tags<<EOF
#
# The other commands work on the release `release` made; for a tag without one, run `release` first. `release`
# runs in a checkout of the tag with its history. The step outputs go to $GITHUB_OUTPUT (default: stdout). gh
# reads GH_TOKEN and GH_REPO.
# X.Y and latest belong to the highest published release, so an older version never takes them back.
# Exit: 0 done | 1 refused or failed | 2 wrong usage.

set -euo pipefail

command="${1:-}"
tag="${2:-}"
case "$command:$#" in
  release:2 | assets:2 | publish:2 | upload:3 | image:3) ;;
  *)
    echo "usage: release-artifacts.sh release|assets|publish <vX.Y.Z> | upload <vX.Y.Z> <dist> | image <vX.Y.Z> <repository>" >&2
    exit 2
    ;;
esac
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || {
  echo "release-artifacts: the tag is vX.Y.Z" >&2
  exit 2
}
version="${tag#v}"
out="${GITHUB_OUTPUT:-/dev/stdout}"

refuse() {
  echo "release-artifacts: $*" >&2
  exit 1
}

release=""
read_release() { # sets $release: {isDraft, assets}
  release="$(gh release view "$tag" --json isDraft,assets)" ||
    refuse "cannot read the GitHub Release $tag; run release-artifacts.sh release $tag first"
}
is_draft() { [ "$(jq -r '.isDraft' <<<"$release")" = true ]; }
attached() { jq -r '.assets[] | select(.state == "uploaded") | .name' <<<"$release"; }
unfinished() { jq -r '.assets[] | select(.state != "uploaded") | .name' <<<"$release"; }
is_attached() { grep -qxF "$1" <<<"$(attached)"; }
digest_of() { # the sha256 GitHub computed for an attached file, or nothing
  jq -r --arg name "$1" '.assets[] | select(.name == $name and .state == "uploaded") | .digest // ""
    | select(startswith("sha256:")) | ltrimstr("sha256:")' <<<"$release"
}
listed() { awk 'NF == 2 { print $2 }' "$@"; } # the names a checksums.txt lists

complete() { # the attached checksums.txt lists files, and each is attached with that checksum
  local sums sum name count=0
  is_attached checksums.txt || return 1
  sums="$(gh release download "$tag" --pattern checksums.txt --output -)" || refuse "cannot read checksums.txt of $tag"
  while read -r sum name; do
    [ -n "$name" ] || continue
    [ "$(digest_of "$name")" = "$sum" ] || return 1
    count=$((count + 1))
  done <<<"$sums"
  [ "$count" -gt 0 ]
}

published_versions() { # X.Y.Z of every published release, one per line
  gh release list --exclude-drafts --exclude-pre-releases --limit 1000 --json tagName |
    jq -r '.[].tagName | select(test("^v[0-9]+\\.[0-9]+\\.[0-9]+$")) | ltrimstr("v")'
}
highest() { sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1; }

case "$command" in
  release)
    if gh release view "$tag" >/dev/null 2>&1; then
      echo "release-artifacts: $tag has a GitHub Release already"
      exit 0
    fi
    notes=(--generate-notes)
    if [ -f cliff.toml ]; then
      notes_file="$(mktemp)"
      # the commits since the previous version; the first version has none, and git-cliff then reads all the history
      # up to the checked-out tag (a bare tag name is no range for it)
      range=()
      since="$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' --exclude 'v*-*' --exclude "$tag" "$tag" 2>/dev/null)" && range=("$since..$tag")
      # cliff.toml asks the GitHub API for the login and the pull request of each change, with the token of the run; a
      # call that fails fails the release, which is started again by hand.
      GITHUB_TOKEN="${GH_TOKEN:-}" git-cliff --config cliff.toml --tag "$tag" --strip header -o "$notes_file" ${range[@]+"${range[@]}"} ||
        refuse "git-cliff did not write the notes of $tag; the release is not made"
      [ -s "$notes_file" ] || refuse "git-cliff wrote no notes for $tag; the release is not made"
      # the link is made here, not by git-cliff: its previous version is the one before by date, which for a patch of
      # an older line is not the release of that line
      [ -z "${since:-}" ] || [ -z "${GH_REPO:-}" ] ||
        printf '\n[Full diff %s…%s](https://github.com/%s/compare/%s...%s)\n' "$since" "$tag" "$GH_REPO" "$since" "$tag" >>"$notes_file"
      notes=(--notes-file "$notes_file")
    fi
    gh release create "$tag" --draft --verify-tag --title "$tag" "${notes[@]}" || refuse "cannot make the release $tag"
    ;;

  assets)
    read_release
    build=true
    if is_attached checksums.txt; then
      complete || refuse "the checksums.txt of $tag does not agree with its files; nothing attached is replaced"
      build=false
    fi
    echo "build=$build" >>"$out"
    ;;

  upload)
    dist="$3"
    [ -s "$dist/checksums.txt" ] || refuse "$dist has no checksums.txt"
    files=()
    while IFS= read -r name; do
      [[ "$name" == *"_${version}_"* ]] || refuse "$name is not a file of $tag"
      [ -f "$dist/$name" ] || refuse "$dist/$name is missing"
      files+=("$dist/$name")
    done < <(listed "$dist/checksums.txt")
    [ "${#files[@]}" -gt 0 ] || refuse "$dist/checksums.txt lists no file"
    (cd "$dist" && shasum -a 256 -c checksums.txt >/dev/null) || refuse "the files of $dist differ from checksums.txt"
    read_release
    ! is_attached checksums.txt || refuse "$tag has a checksums.txt already; nothing attached is replaced"
    # A build is not repeatable (it carries its time), so a file attached by an earlier run stays and
    # checksums.txt records it as it is.
    work="$(mktemp -d)"
    trap 'rm -rf "$work"' EXIT
    missing=()
    for file in "${files[@]}"; do
      name="${file##*/}"
      if is_attached "$name"; then
        sum="$(digest_of "$name")"
        [ -n "$sum" ] || refuse "GitHub gives no sha256 of the attached $name"
      else
        sum="$(shasum -a 256 "$file" | cut -d' ' -f1)"
        missing+=("$file")
      fi
      printf '%s  %s\n' "$sum" "$name" >>"$work/checksums.txt"
    done
    # what is left of an upload that never finished was never downloadable, and holds its name
    while IFS= read -r name; do
      [ -n "$name" ] || continue
      gh release delete-asset "$tag" "$name" --yes || refuse "cannot remove the unfinished upload $name of $tag"
    done <<<"$(unfinished)"
    if [ "${#missing[@]}" -gt 0 ]; then
      gh release upload "$tag" "${missing[@]}" || refuse "cannot upload the files of $tag"
    fi
    # checksums.txt goes last: its presence says the set is whole
    gh release upload "$tag" "$work/checksums.txt" || refuse "cannot upload checksums.txt of $tag"
    ;;

  publish)
    read_release
    if ! is_draft; then
      echo "release-artifacts: $tag is published already, its title, notes and latest are left as they are"
      exit 0
    fi
    complete || refuse "the checksums.txt of the draft $tag does not agree with its files; it stays a draft"
    versions="$(published_versions)" || refuse "cannot list the published releases"
    latest=false
    [ "$(printf '%s\n' "$versions" "$version" | highest)" != "$version" ] || latest=true
    gh release edit "$tag" --draft=false --latest="$latest" || refuse "cannot publish the draft $tag"
    ;;

  image)
    repository="$3"
    versions="$(published_versions)" || refuse "cannot list the published releases"
    grep -qxF "$version" <<<"$versions" || refuse "the release $tag is not published"
    minor="${version%.*}"
    moving=()
    [ "$(grep "^${minor//./\\.}\\." <<<"$versions" | highest)" != "$version" ] || moving+=("$repository:$minor")
    [ "$(highest <<<"$versions")" != "$version" ] || moving+=("$repository:latest")

    if answer="$(docker buildx imagetools inspect "$repository:$version" 2>&1)"; then
      if [ "${#moving[@]}" -gt 0 ]; then
        args=()
        for name in "${moving[@]}"; do args+=(--tag "$name"); done
        docker buildx imagetools create "${args[@]}" "$repository:$version" || refuse "cannot move the tags to $repository:$version"
      fi
      echo "push=false" >>"$out"
    elif grep -q 'not found' <<<"$answer"; then
      {
        echo "push=true"
        echo "tags<<EOF"
        printf '%s\n' "$repository:$version" ${moving[@]+"${moving[@]}"}
        echo "EOF"
      } >>"$out"
    else
      refuse "cannot ask the registry for $repository:$version: $answer"
    fi
    ;;
esac
