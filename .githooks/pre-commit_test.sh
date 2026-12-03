#!/usr/bin/env bash
#
# pre-commit_test.sh — tests for what pre-commit does with an unformatted file of a commit.
#
# Hermetic: a repository in a temp directory, and stubs of shfmt and gofmt whose one rule is "no two spaces in a row".
# The hook runs as git runs it, through `git commit` with core.hooksPath.

set -uo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

pass=0
fail=0
check() {
  if [ "$2" = "$3" ]; then
    printf '  ✓ %s\n' "$1"
    pass=$((pass + 1))
  else
    printf '  ✗ %s\n     expected [%s], got [%s]\n' "$1" "$3" "$2"
    fail=$((fail + 1))
  fi
}

mkdir -p "$tmp/bin" "$tmp/repo/.githooks"
# shfmt -i 2 -ci [-w] <file>: prints the formatted file, or writes it; a file that says SYNTAX cannot be parsed
cat >"$tmp/bin/shfmt" <<'STUB'
#!/usr/bin/env bash
file="${!#}"
grep -q SYNTAX "$file" && exit 2
out="$(sed 's/  */ /g' "$file")"
case " $* " in *' -w '*) printf '%s\n' "$out" >"$file" ;; *) printf '%s\n' "$out" ;; esac
STUB
# gofmt [-l | -w] <file>: lists a file that is not formatted, or writes it; a file that says SYNTAX cannot be parsed
cat >"$tmp/bin/gofmt" <<'STUB'
#!/usr/bin/env bash
file="${!#}"
grep -q SYNTAX "$file" && exit 2
out="$(sed 's/  */ /g' "$file")"
case " $* " in
  *' -w '*) printf '%s\n' "$out" >"$file" ;;
  *' -l '*) printf '%s\n' "$out" | cmp -s - "$file" || echo "$file" ;;
  *) printf '%s\n' "$out" ;;
esac
STUB
chmod +x "$tmp/bin/shfmt" "$tmp/bin/gofmt"
cp "$here/pre-commit" "$here/format-check" "$tmp/repo/.githooks/"
chmod +x "$tmp/repo/.githooks/"*
export PATH="$tmp/bin:$PATH" GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
cd "$tmp/repo" || exit 1
git init -q
git config user.email t@t
git config user.name t
echo 'one two' >kept.sh
echo 'package p' >kept.go
git add kept.sh kept.go
git commit -qm base
git config core.hooksPath .githooks

commit() { # <git commit args...> -> exit code in $rc, output in $tmp/out
  rc=0
  git commit -qm c "$@" >"$tmp/out" 2>&1 || rc=$?
}
reset() {
  git reset -q --hard
  git clean -fdq -e .githooks
}
tracked_changes() { git status --short --untracked-files=no | tr -d '\n'; }

echo "pre-commit:"

printf 'a   b\n' >bad.go
printf 'c   d\n' >'bad one.sh'
git add bad.go 'bad one.sh'
commit
check "unformatted files: committed" "$rc" 0
check "unformatted Go: formatted in the commit" "$(git show HEAD:bad.go 2>/dev/null)" 'a b'
check "unformatted shell, a space in its name: formatted in the commit" "$(git show 'HEAD:bad one.sh' 2>/dev/null)" 'c d'
check "unformatted files: the working copy is the commit" "$(tracked_changes)" ""
check "unformatted files: said" "$(grep -c 'bad.go' "$tmp/out")" 1
reset

printf 'x y\n' >good.sh
printf 'package q\n' >good.go
git add good.sh good.go
commit
check "formatted files: committed" "$rc" 0
check "formatted files: nothing said" "$(cat "$tmp/out")" ""
reset

printf 'p   q\n' >part.sh
git add part.sh
printf 'p   q\nnot staged\n' >part.sh
commit
check "unformatted file staged in part: refused" "$rc" 1
check "unformatted file staged in part: named" "$(grep -c '  part.sh' "$tmp/out")" 1
check "unformatted file staged in part: the index is untouched" "$(git show :part.sh)" 'p   q'
check "unformatted file staged in part: the working copy is untouched" "$(cat part.sh)" "$(printf 'p   q\nnot staged')"
reset

printf 'p q\n' >part-good.sh
git add part-good.sh
printf 'p q\nnot   staged\n' >part-good.sh
commit
check "formatted file staged in part: committed as staged" "$rc:$(git show HEAD:part-good.sh 2>/dev/null)" '0:p q'
reset

printf 'one   three\n' >kept.sh
commit -a
check "commit -a: formatted in the commit" "$rc:$(git show HEAD:kept.sh)" '0:one three'
check "commit -a: the index and the working copy are the commit" "$(tracked_changes)" ""
reset

# `git commit <path>` commits from an index of its own: what the hook adds there never reaches the repository's index.
printf 'one   four\n' >kept.sh
commit kept.sh
check "commit <path> of an unformatted file: refused" "$rc" 1
check "commit <path> of an unformatted file: the working copy is untouched" "$(cat kept.sh)" 'one   four'
reset

printf 'SYNTAX   x\n' >broken.go
git add broken.go
commit
check "file the formatter cannot read: refused" "$rc" 1
check "file the formatter cannot read: the working copy is untouched" "$(cat broken.go)" 'SYNTAX   x'
reset

printf 'a   b\n' >only.go
git add only.go
rc=0
bash .githooks/format-check --all >/dev/null 2>&1 || rc=$?
check "format-check --all, as CI runs it: refuses" "$rc" 1
check "format-check --all, as CI runs it: changes nothing" "$(cat only.go)" 'a   b'

echo "pre-commit: $pass passed, $fail failed"
[ "$fail" = 0 ]
