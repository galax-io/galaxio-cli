#!/usr/bin/env bash
#
# check-speed_test.sh — tests for scripts/check-speed.sh (BCKLG-1589).
#
# Hermetic: the rules of `judge` are checked on measurement files this suite writes, and
# `measure` runs with a stub `go` on a throwaway git repository, so there is no network, no real
# build and no clock.
#
# shellcheck disable=SC2001,SC2016 # the expected messages hold backticks and `$` as printed

set -uo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
script="$here/check-speed.sh"
ci="$here/../.github/workflows/ci.yml"
tmp="$(cd "$(mktemp -d)" && pwd -P)"
trap 'rm -rf "$tmp"' EXIT

readonly TEXT_PRINT=BenchmarkReport/text-print
readonly TEXT_EXPORT=BenchmarkReport/text-export
readonly BINARY_PRINT=BenchmarkReport/binary-print
readonly BINARY_EXPORT=BenchmarkReport/binary-export
readonly NAMES="$TEXT_PRINT $TEXT_EXPORT $BINARY_PRINT $BINARY_EXPORT"

pass=0
fail=0
out=""
status=0

check() {
  local description=$1
  shift
  if "$@"; then
    printf '  PASS %s\n' "$description"
    pass=$((pass + 1))
  else
    printf '  FAIL %s\n       exit %s, output:\n' "$description" "$status" >&2
    sed 's/^/       | /' <<<"$out" >&2
    fail=$((fail + 1))
  fi
}

run() {
  : >"$tmp/summary.md"
  out="$(GITHUB_STEP_SUMMARY="$tmp/summary.md" "$script" "$@" 2>&1)"
  status=$?
}
exits() { [ "$status" -eq "$1" ]; }
says() { grep -qF -- "$1" <<<"$out"; }
silent_on() { ! grep -qF -- "$1" <<<"$out"; }
summary_says() { grep -qF -- "$1" "$tmp/summary.md"; }

six() { echo "$1 $1 $1 $1 $1 $1"; }

# series <file> <name> <times> <allocations> <bytes> — one line of benchmark output per time;
# the three lists have the same length.
series() {
  local file=$1 name=$2 i
  local -a times allocs bytes
  read -r -a times <<<"$3"
  read -r -a allocs <<<"$4"
  read -r -a bytes <<<"$5"
  for i in "${!times[@]}"; do
    printf '%s-4 \t       2\t %s ns/op\t 51.38 MB/s\t %s B/op\t %s allocs/op\n' \
      "$name" "${times[$i]}" "${bytes[$i]}" "${allocs[$i]}" >>"$file"
  done
}

sets=0
fresh() {
  sets=$((sets + 1))
  dir="$tmp/set$sets"
  mkdir "$dir"
  printf 'goos: linux\ngoarch: amd64\n' | tee "$dir/base.txt" >"$dir/head.txt"
}

# same_set — base and head alike: 100 ms, 1000 allocations and 2000000 bytes for each.
same_set() {
  fresh
  local f name
  for f in base head; do
    for name in $NAMES; do
      series "$dir/$f.txt" "$name" "$(six 100000000)" "$(six 1000)" "$(six 2000000)"
    done
  done
}

# replace <file> <name> <times> <allocations> <bytes> — the runs of one benchmark anew.
replace() {
  grep -vF "$2-4" "$dir/$1.txt" >"$dir/x"
  mv "$dir/x" "$dir/$1.txt"
  series "$dir/$1.txt" "$2" "$3" "$4" "$5"
}

# head_of <times> <allocations> <bytes> — a set whose head differs in text-print only.
head_of() {
  same_set
  replace head "$TEXT_PRINT" "$1" "$2" "$3"
}

# ---- judge: what passes and what does not ---------------------------------------------
echo "judge"

same_set
run judge "$dir"
check "the same code passes" exits 0
check "and a benchmark is shown with both sides of each figure" \
  says "$TEXT_PRINT: time 100 -> 100 ms (+0.0%), allocations 1000 -> 1000 (+0.0%), 1.9 -> 1.9 MiB (+0.0%): ok"
for name in $NAMES; do
  check "$name is judged" says "$name: time 100 -> 100 ms"
done
check "the summary has the table" \
  summary_says "| $BINARY_EXPORT | 100 -> 100 (+0.0%) | 1000 -> 1000 (+0.0%) | 1.9 -> 1.9 (+0.0%) | ok |"
check "and the verdict" summary_says "no benchmark is over the 15% limit"

head_of "$(six 50000000)" "$(six 500)" "$(six 1000000)"
run judge "$dir"
check "a faster change passes" exits 0
check "and the gain is shown" says "time 100 -> 50 ms (-50.0%), allocations 1000 -> 500 (-50.0%)"

head_of "$(six 115000000)" "$(six 1000)" "$(six 2000000)"
run judge "$dir"
check "time up by exactly 15% passes" exits 0

head_of "$(six 115100000)" "$(six 1000)" "$(six 2000000)"
run judge "$dir"
check "time up by 15.1% fails" exits 1
check "and the line names the benchmark, both times and the growth" \
  says "$TEXT_PRINT: time 100 -> 115 ms (+15.1%), allocations 1000 -> 1000 (+0.0%), 1.9 -> 1.9 MiB (+0.0%): slower than the 15% limit"
check "the other benchmarks are still ok" says "$TEXT_EXPORT: time 100 -> 100 ms (+0.0%), allocations 1000 -> 1000 (+0.0%), 1.9 -> 1.9 MiB (+0.0%): ok"
check "the summary names it" summary_says "| $TEXT_PRINT | 100 -> 115 (+15.1%) | 1000 -> 1000 (+0.0%) | 1.9 -> 1.9 (+0.0%) | slower than the 15% limit |"

head_of "$(six 100000000)" "$(six 1150)" "$(six 2000000)"
run judge "$dir"
check "allocations up by exactly 15% pass" exits 0

head_of "$(six 100000000)" "$(six 1151)" "$(six 2000000)"
run judge "$dir"
check "allocations up by 15.1% fail" exits 1
check "and are named" says "allocations 1000 -> 1151 (+15.1%), 1.9 -> 1.9 MiB (+0.0%): more allocations than the 15% limit"

head_of "$(six 100000000)" "$(six 1000)" "$(six 2300000)"
run judge "$dir"
check "bytes up by exactly 15% pass" exits 0

head_of "$(six 100000000)" "$(six 1000)" "$(six 2302000)"
run judge "$dir"
check "bytes up by 15.1% fail" exits 1
check "and are named" says "1.9 -> 2.2 MiB (+15.1%): more bytes than the 15% limit"

head_of "$(six 120000000)" "$(six 1200)" "$(six 2400000)"
run judge "$dir"
check "all three together fail" exits 1
check "and all are named" says "slower, more allocations, more bytes than the 15% limit"

head_of "100000000 100000000 500000000 100000000 100000000 100000000" "$(six 1000)" "$(six 2000000)"
run judge "$dir"
check "one slow run out of six changes nothing" exits 0
check "not even the printed time" says "$TEXT_PRINT: time 100 -> 100 ms (+0.0%)"

head_of "140000000 100000000 140000000 100000000 100000000 140000000" "$(six 1000)" "$(six 2000000)"
run judge "$dir"
check "three slow runs out of six move the mean of the middle two" exits 1
check "which is what is printed" says "$TEXT_PRINT: time 100 -> 120 ms (+20.0%)"

same_set
for f in base head; do
  replace "$f" "$TEXT_PRINT" "$(six 100000000)" "$(six 0)" "$(six 0)"
done
run judge "$dir"
check "no allocations on either side passes" exits 0
replace head "$TEXT_PRINT" "$(six 100000000)" "$(six 1)" "$(six 0)"
run judge "$dir"
check "any allocation over a base of none fails" exits 1
check "and is shown as new" says "allocations 0 -> 1 (new)"

head_of "$(six 115100000)" "$(six 1000)" "$(six 2000000)"
mkdir "$tmp/bin"
cat >"$tmp/bin/awk" <<STUB
#!/usr/bin/env bash
printf '%s\n' "\${LC_ALL:-unset}" >>"$tmp/locale.log"
exec $(command -v awk) "\$@"
STUB
chmod +x "$tmp/bin/awk"
{ PATH="$tmp/bin:$PATH" LC_ALL=ru_RU.UTF-8 run judge "$dir"; } 2>/dev/null
check "awk reads the numbers in the C locale, whatever the contributor's is" \
  test "$(sort -u "$tmp/locale.log" 2>/dev/null)" = C
check "so the answer is the same" exits 1

same_set
replace head "$BINARY_EXPORT" "$(six 120000000)" "$(six 1000)" "$(six 2000000)"
run judge "$dir"
check "a slowdown of the last benchmark alone fails too" exits 1
check "and it is the one named" says "$BINARY_EXPORT: time 100 -> 120 ms (+20.0%)"

same_set
sed 's/-4 / /' "$dir/base.txt" >"$dir/x" && mv "$dir/x" "$dir/base.txt"
sed 's/-4 / /' "$dir/head.txt" >"$dir/x" && mv "$dir/x" "$dir/head.txt"
run judge "$dir"
check "names without the processor suffix of one processor are read" exits 0

same_set
out="$(env -u GITHUB_STEP_SUMMARY "$script" judge "$dir" 2>&1)"
status=$?
check "without a job summary the answer is the same" exits 0

head_of "$(six 115100000)" "$(six 1000)" "$(six 2000000)"

# ---- judge: a deliberate slowdown -----------------------------------------------------
echo "judge --allow-slower"

run judge "$dir"
check "without the label a slowdown fails" exits 1
check "and it says how to repeat the comparison" says "scripts/check-speed.sh measure origin/main"
check "and how to let a deliberate one through" says 'label it `slower`'
check "and that a re-run of the job reads the label" says "run the speed job again"

run judge --allow-slower "$dir"
check "with it the slowdown passes" exits 0
check "and is shown" says "(+15.1%), allocations 1000 -> 1000 (+0.0%), 1.9 -> 1.9 MiB (+0.0%): slower than the 15% limit"
check "and the summary says why it passed" summary_says "allowed: the pull request is labelled slower"

unbuildable_base() {
  fresh
  rm "$dir/base.txt" "$dir/head.txt"
  printf './report_bench_test.go:12:3: undefined: reporttest.BinaryLog\n' >"$dir/base-failed.txt"
}
unbuildable_base
run judge "$dir"
check "a base the benchmark does not build on fails without the label" exits 1
check "and the build error is shown" says "undefined: reporttest.BinaryLog"
check "and what to do" says 'label it `slower`'
check "and the summary has the error" summary_says "undefined: reporttest.BinaryLog"

run judge --allow-slower "$dir"
check "and passes with it" exits 0
check "still showing the error" says "undefined: reporttest.BinaryLog"
check "and the summary says why it passed" summary_says "allowed: the pull request is labelled slower"

unbuildable_base
printf 'undefined: unterminated' >"$dir/base-failed.txt"
run judge "$dir"
check "an error without a last newline keeps the fence on its own line" grep -qx '```' "$tmp/summary.md"

# ---- judge: a set that cannot be judged -------------------------------------------------
echo "judge: not a complete set"

refused() {
  run judge "$dir"
  check "$1: exits 2" exits 2
  check "$1: says why" says "$2"
  run judge --allow-slower "$dir"
  check "$1: the label does not help" exits 2
}

# with_line <printf format> — a set whose head has five good runs of text-print and this one.
with_line() {
  head_of "100000000 100000000 100000000 100000000 100000000" "1000 1000 1000 1000 1000" \
    "2000000 2000000 2000000 2000000 2000000"
  # shellcheck disable=SC2059
  printf "$1\n" "$TEXT_PRINT-4" >>"$dir/head.txt"
}

same_set
rm "$dir/head.txt"
refused "no head.txt" "head.txt"

same_set
rm "$dir/base.txt"
refused "no base.txt" "base.txt"

same_set
: >"$dir/head.txt"
refused "an empty head.txt" "head.txt"

same_set
grep -vF "$BINARY_PRINT" "$dir/head.txt" >"$dir/x"
mv "$dir/x" "$dir/head.txt"
refused "a benchmark missing from the head" "$BINARY_PRINT"

same_set
grep -vF "$BINARY_PRINT" "$dir/base.txt" >"$dir/x"
mv "$dir/x" "$dir/base.txt"
refused "a benchmark missing from the base" "base.txt"

same_set
series "$dir/base.txt" "$TEXT_PRINT" 100000000 1000 2000000
refused "seven runs in the base" "base.txt"

same_set
series "$dir/base.txt" BenchmarkScan/size=64MiB "$(six 1000)" "$(six 100)" "$(six 100)"
refused "a benchmark nobody asked for" "BenchmarkScan/size=64MiB"

head_of "100000000 100000000 100000000 100000000 100000000" "1000 1000 1000 1000 1000" \
  "2000000 2000000 2000000 2000000 2000000"
refused "five runs" "5 times"

same_set
series "$dir/head.txt" "$TEXT_PRINT" 100000000 1000 2000000
refused "seven runs" "7 times"

with_line '%s 2 2000000 B/op 1000 allocs/op'
refused "a run without a time" "ns/op"
with_line '%s 2 100000000 ns/op 1000 allocs/op'
refused "a run without bytes" "B/op"
with_line '%s 2 100000000 ns/op 2000000 B/op'
refused "a run without allocations" "allocs/op"
with_line '%s 2 0 ns/op 2000000 B/op 1000 allocs/op'
refused "a time of zero" "ns/op"
with_line '%s 2 -5 ns/op 2000000 B/op 1000 allocs/op'
refused "a negative time" "ns/op"
with_line '%s 2 NaN ns/op 2000000 B/op 1000 allocs/op'
refused "a time that is not a number" "ns/op"
with_line '%s 2 100000000 ns/op 2000000 B/op -1 allocs/op'
refused "negative allocations" "allocs/op"

unbuildable_base
: >"$dir/base-failed.txt"
refused "an empty base-failed.txt" "base-failed.txt"

same_set
printf 'undefined: x\n' >"$dir/base-failed.txt"
refused "base-failed.txt next to measurements" "base-failed.txt"

# ---- judge: the last release --------------------------------------------------------------
echo "judge: the last release"

# released <times of text-print> — a same set with a release measured next to it.
released() {
  same_set
  local name
  for name in $NAMES; do
    series "$dir/release.txt" "$name" "$(six 100000000)" "$(six 1000)" "$(six 2000000)"
  done
  replace release "$TEXT_PRINT" "$1" "$(six 4000)" "$(six 4000000)"
  echo v1.10.0 >"$dir/release-name.txt"
}

released "$(six 200000000)"
run judge "$dir"
check "a release is compared in the same answer" exits 0
check "it is named, and said to be for information" says "against v1.10.0, for information"
check "with all three figures" \
  says "$TEXT_PRINT: time 200 -> 100 ms (-50.0%), allocations 4000 -> 1000 (-75.0%), 3.8 -> 1.9 MiB (-50.0%)"
check "the summary has its table" summary_says "Against v1.10.0, for information; it never fails a pull request."
check "with the row" summary_says "| $TEXT_PRINT | 200 -> 100 (-50.0%) | 4000 -> 1000 (-75.0%) | 3.8 -> 1.9 (-50.0%) |"

released "$(six 50000000)"
run judge "$dir"
check "a change much slower than the release still passes" exits 0
check "and shows it" says "$TEXT_PRINT: time 50 -> 100 ms (+100.0%)"

released "$(six 100000000)"
grep -vF "$TEXT_EXPORT" "$dir/release.txt" >"$dir/x"
mv "$dir/x" "$dir/release.txt"
printf -- '%s-4 \t--- FAIL: %s\n    report_bench_test.go:70: exit code 2: unknown flag\n' "$TEXT_EXPORT" "$TEXT_EXPORT" >>"$dir/release.txt"
run judge "$dir"
check "a benchmark the release fails changes nothing" exits 0
check "and is shown as not measured" says "$TEXT_EXPORT: n/a"
check "the others are compared" says "$TEXT_PRINT: time 100 -> 100 ms (+0.0%), allocations 4000 -> 1000"

released "$(six 100000000)"
printf '%s-4 2 100000000 ns/op\n' "$TEXT_PRINT" >>"$dir/release.txt"
run judge "$dir"
check "an unreadable release set changes nothing either" exits 0
check "and says so" says "v1.10.0 is not measured"

same_set
echo v1.10.0 >"$dir/release-name.txt"
printf './report_bench_test.go:9:2: undefined: execute\n' >"$dir/release-failed.txt"
run judge "$dir"
check "a release the benchmark does not build on changes nothing" exits 0
check "it is named with the reason" says "v1.10.0 is not measured"
check "in the summary too" summary_says "undefined: execute"

same_set
printf 'goos: linux\npanic: no recording found' >"$dir/release.txt"
printf 'panic: no recording found' >"$dir/release-failed.txt"
echo v1.10.0 >"$dir/release-name.txt"
run judge "$dir"
check "a release that ran no benchmark at all is not measured" says "v1.10.0 is not measured"
check "with no table of nothing" silent_on "n/a"
check "and the reason does not run into the next line" grep -qx '  panic: no recording found' <<<"$out"

same_set
echo "there is no release tag" >"$dir/release-failed.txt"
run judge "$dir"
check "without a release tag the answer is the same" exits 0
check "and says there is none" says "there is no release tag"

# ---- measure: a stub go on a repository of tagged commits ---------------------------------
echo "measure"

# The stub builds a program that prints a run of each benchmark. The builds and every run go to
# journal.log with the version of the tree they belong to, their directory and arguments.
# FAIL_BUILD and FAIL_RUN name the versions whose build or run fails.
stub="$tmp/stub"
journal="$tmp/journal.log"
mkdir "$stub"
cat >"$stub/program" <<'STUB'
#!/usr/bin/env bash
printf 'run %s %s %s\n' "$VERSION" "$(cat ../../version)|$(basename "$(pwd -P)")" "$*" >>"$JOURNAL"
[[ " ${FAIL_RUN:-} " != *" $VERSION "* ]] || { echo "panic: no recording found"; exit 1; }
[ "${FAIL_LATE:-}" != "$VERSION" ] || [ "$(grep -c "^run $VERSION " "$JOURNAL")" -lt 4 ] || { echo "panic: killed"; exit 1; }
echo "goos: linux"
for name in $BENCH_NAMES; do
  printf '%s-4 \t 2\t 100000000 ns/op\t 51.38 MB/s\t 2000000 B/op\t 1000 allocs/op\n' "$name"
done
STUB
cat >"$stub/go" <<'STUB'
#!/usr/bin/env bash
version="$(cat ../../version)"
if [ "$1" = list ]; then
  printf 'workspace %s\n' "${GOWORK:-}" >>"$JOURNAL"
  echo "main.go root.go"
  exit 0
fi
{
  printf 'build %s %s\n' "$version" "$(cat report_bench_test.go)"
  printf 'support %s %s\n' "$version" "$(cd ../../internal/report/reporttest && cat ./*.go | tr '\n' ' ')"
  printf 'recording %s %s\n' "$version" "$(cat ../../internal/report/testdata/corpus/gatling/3.12.0/simulation.log)"
  printf 'workspace %s\n' "${GOWORK:-}"
  printf 'arguments %s\n' "$(sed 's/ -o [^ ]*//' <<<"$*")"
} >>"$JOURNAL"
[[ " ${FAIL_BUILD:-} " != *" $version "* ]] || { echo "./report_bench_test.go:1:1: undefined: thing" >&2; exit 1; }
while [ "$1" != -o ]; do shift; done
{ printf '#!/usr/bin/env bash\nVERSION=%s\n' "$version"; tail -n +2 "$PROGRAM"; } >"$2"
chmod +x "$2"
STUB
# mktemp of macOS does not read TMPDIR, so the one here makes the directory where the test looks.
cat >"$stub/mktemp" <<STUB
#!/usr/bin/env bash
exec "$(command -v mktemp)" -d "$tmp/tmpdir/work.XXXXXX"
STUB
# FAIL_COPY names the tree, base or release, whose copy of the benchmark fails.
cat >"$stub/cp" <<STUB
#!/usr/bin/env bash
if [ -n "\${FAIL_COPY:-}" ] && [[ "\${@: -1}" == */work.*/"\$FAIL_COPY"/*_bench_test.go ]]; then
  echo "cp: no space left on device" >&2
  exit 1
fi
exec "$(command -v cp)" "\$@"
STUB
chmod +x "$stub/go" "$stub/mktemp" "$stub/cp"

export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
repo="$tmp/repo"
git init -q -b main "$repo"
git -C "$repo" config user.name test
git -C "$repo" config user.email test@example.com
git -C "$repo" config core.hooksPath "$tmp/hooks"

# commit_version <version> — commits a tree of that version, the files of the benchmark included.
commit_version() {
  local recording="$repo/internal/report/testdata/corpus/gatling/3.12.0"
  mkdir -p "$repo/cmd/galaxio" "$repo/internal/report/reporttest" "$recording"
  echo "$1" >"$repo/version"
  echo "$1-bench" >"$repo/cmd/galaxio/report_bench_test.go"
  echo "package main" >"$repo/cmd/galaxio/main.go"
  echo "$1-binary" >"$repo/internal/report/reporttest/binary.go"
  echo "$1-replay" >"$repo/internal/report/reporttest/replay.go"
  echo "$1-etalon" >"$repo/internal/report/reporttest/etalon.go"
  echo "$1-recording" >"$recording/simulation.log"
  git -C "$repo" add -A
  git -C "$repo" commit -q -m "$1"
}
commit_version older
git -C "$repo" tag v1.2.0
commit_version released
git -C "$repo" tag v1.10.0
commit_version old
git -C "$repo" checkout -q -b change
commit_version new
git -C "$repo" tag v2.0.0-rc.1
git -C "$repo" worktree add -q "$tmp/main-is-open-here" main
mkdir "$tmp/hooks"
printf '#!/bin/sh\necho ran >>"%s"\n' "$tmp/hook.log" >"$tmp/hooks/post-checkout"
chmod +x "$tmp/hooks/post-checkout"
worktrees="$(git -C "$repo" worktree list)"

measured() {
  : >"$journal"
  mkdir -p "$tmp/tmpdir"
  cd "$repo" || exit 1
  PATH="$stub:$PATH" PROGRAM="$stub/program" JOURNAL="$journal" BENCH_NAMES="$NAMES" run measure "$@"
  cd "$here" || exit 1
}

journaled() { grep -qxF -- "$1" "$journal"; }
nothing_left() {
  [ "$(git -C "$repo" worktree list)" = "$worktrees" ] && [ -z "$(git -C "$repo" status --porcelain)" ] &&
    [ -z "$(ls -A "$tmp/tmpdir")" ] && [ ! -e "$tmp/hook.log" ]
}
holds() { [ "$(cd "$1" 2>/dev/null && echo *)" = "$2" ]; }
order() { sed -n "s/^run \([a-z]*\) .* $1\$/\1/p" "$journal" | tr '\n' ' '; }

GOWORK="$tmp/go.work" measured main "$tmp/out/a"
check "it succeeds against a branch open elsewhere" exits 0
check "into a directory that was not there" holds "$tmp/out/a" "base.txt head.txt release-name.txt release.txt"
check "the release is the highest vX.Y.Z, not a candidate" test "$(cat "$tmp/out/a/release-name.txt")" = v1.10.0
check "six rounds of three, the order turned in every other one" \
  test "$(order 2x)" = "old new released released new old old new released released new old old new released released new old "
check "after one trial run of this checkout and of the base" test "$(order 1x)" = "new old "
check "this checkout is built as it is" journaled "support new new-binary new-etalon new-replay "
for version in old released; do
  check "$version gets only the support files the benchmark needs" journaled "support $version new-binary new-replay "
done
for version in new old released; do
  check "$version is built with the benchmark of this checkout" journaled "build $version new-bench"
  check "$version with its recording" journaled "recording $version new-recording"
done
check "each outside any workspace, which would give the base the code of this checkout" \
  test "$(grep -cxF 'workspace off' "$journal")" = 6
check "from the files of the package and the benchmark" \
  test "$(grep -cxF 'arguments test -c main.go root.go report_bench_test.go' "$journal")" = 3
bench='-test.run ^$ -test.bench ^BenchmarkReport$ -test.benchmem -test.benchtime 2x'
check "the base runs inside its own tree" journaled "run old old|galaxio $bench"
check "and so does this checkout" journaled "run new new|galaxio $bench"
check "and the release" journaled "run released released|galaxio $bench"
check "nothing is left behind, and no hook ran" nothing_left
run judge "$tmp/out/a"
check "judge reads what measure wrote" exits 0
check "the release included" says "against v1.10.0, for information"

mkdir -p "$repo/cmd/galaxio/deep"
: >"$journal"
cd "$repo/cmd/galaxio" || exit 1
PATH="$stub:$PATH" PROGRAM="$stub/program" JOURNAL="$journal" BENCH_NAMES="$NAMES" run measure main ../../below
cd "$here" || exit 1
check "from a subdirectory the directory is taken from there" holds "$repo/below" "base.txt head.txt release-name.txt release.txt"
rm -rf "$repo/below" "$repo/cmd/galaxio/deep"

FAIL_LATE=old measured main "$tmp/out/a"
check "a base that fails in the middle of the measurement exits 2" exits 2
check "and is named" says "the benchmark of the base failed"
check "nothing is left behind after it" nothing_left

FAIL_LATE=new measured main "$tmp/out/a"
check "so does this checkout" exits 2
check "and is named" says "the benchmark of this checkout failed"

FAIL_COPY=base measured main "$tmp/out/a"
check "a base whose files cannot be copied exits 2" exits 2
check "with the reason" says "no space left on device"
check "nothing is left behind after it" nothing_left

FAIL_COPY=release measured main "$tmp/out/a"
check "a release whose files cannot be copied does not stop the measurement" exits 0
check "it is not said to be measured" silent_on "and v1.10.0"
check "the reason recorded is its own" grep -qF 'no space left on device' "$tmp/out/a/release-failed.txt"
check "and no output of the base" test "$(grep -c '^Benchmark' "$tmp/out/a/release-failed.txt")" = 0
check "without runs of the release" test ! -e "$tmp/out/a/release.txt"

measured main ""
check "a directory that cannot be made exits 2" exits 2
mkdir -p "$tmp/no-repo"
cd "$tmp/no-repo" || exit 1
run measure main "$tmp/out/none"
cd "$here" || exit 1
check "outside a repository exits 2" exits 2

measured main ../relative/out
check "a relative directory is taken from where the script was called" \
  holds "$tmp/relative/out" "base.txt head.txt release-name.txt release.txt"

echo stale >"$tmp/out/a/base-failed.txt"
measured main "$tmp/out/a"
check "an old set is replaced, not added to" holds "$tmp/out/a" "base.txt head.txt release-name.txt release.txt"
check "six runs in it" test "$(grep -c "^$TEXT_PRINT-" "$tmp/out/a/base.txt")" = 6

FAIL_BUILD=old measured main "$tmp/out/a"
check "a base that does not build is an answer, not a failure" exits 0
check "it is recorded, and the old runs are gone" holds "$tmp/out/a" "base-failed.txt"
check "with the build error" grep -qF 'undefined: thing' "$tmp/out/a/base-failed.txt"
check "nothing is left behind after it" nothing_left

FAIL_BUILD=new measured main "$tmp/out/a"
check "a checkout that does not build exits 2" exits 2
check "and says which" says "this checkout does not build"
check "with the build error" says "undefined: thing"
check "nothing is left behind after it" nothing_left

FAIL_RUN=old measured main "$tmp/out/a"
check "a base the benchmark fails on is an answer too" exits 0
check "it is recorded" holds "$tmp/out/a" "base-failed.txt"
check "with the output of the run" grep -qF 'no recording found' "$tmp/out/a/base-failed.txt"

FAIL_RUN="old new" measured main "$tmp/out/a"
check "a benchmark that fails on both is this checkout's fault" exits 2
check "and it says so" says "the benchmark of this checkout does not build or run"
check "with nothing recorded for judge to pass" test ! -e "$tmp/out/a/base-failed.txt"

FAIL_BUILD=released measured main "$tmp/out/a"
check "a release that does not build does not stop the measurement" exits 0
check "it is recorded next to the runs" holds "$tmp/out/a" "base.txt head.txt release-failed.txt release-name.txt"
check "with the build error" grep -qF 'undefined: thing' "$tmp/out/a/release-failed.txt"
check "the others run six times" test "$(order 2x)" = "old new new old old new new old old new new old "
run judge "$tmp/out/a"
check "and judge passes it" exits 0

FAIL_RUN=released measured main "$tmp/out/a"
check "a release whose benchmarks fail does not stop the measurement either" exits 0
run judge "$tmp/out/a"
check "and judge passes it too" exits 0
check "saying it is not measured" says "v1.10.0 is not measured"
check "with the output of the release as the reason" summary_says "no recording found"

git -C "$repo" tag -d v1.2.0 v1.10.0 >/dev/null
measured main "$tmp/out/a"
check "a repository without a release tag is measured" exits 0
check "and says so" grep -qF 'there is no release tag' "$tmp/out/a/release-failed.txt"
git -C "$repo" tag v1.10.0 main~1

measured no-such-branch "$tmp/out/a"
check "an unknown base exits 2" exits 2
check "and is named" says "no commit no-such-branch"
check "nothing is left behind after it" nothing_left

# ---- a directory whose name awk could take for an assignment --------------------------------
same_set
mv "$dir" "$tmp/a=b"
cd "$tmp" || exit 1
run judge a=b
cd "$here" || exit 1
check "a relative directory named a=b is read" exits 0
run judge "$tmp/not-there"
check "a directory that is not there exits 2" exits 2

# ---- usage --------------------------------------------------------------------------------
echo "usage"
same_set
run judge --force "$dir"
check "an unknown option exits 2" exits 2
check "and is named" says "--force"
run judge
check "a missing directory argument exits 2" exits 2
run judge "$dir" extra
check "an argument too many exits 2" exits 2
run measure main
check "measure refuses a missing argument" exits 2
run
check "no command exits 2" exits 2
run weigh "$dir"
check "an unknown command exits 2" exits 2
check "and is named" says "weigh"
run --help
check "--help exits 0" exits 0
check "and shows both commands" says "measure <base> <out-dir>"
check "it runs by its name, as the instructions call it" test -x "$script"

# ---- CI: the job that runs it -------------------------------------------------------------
echo "ci.yml"

job="$(awk '/^  speed:$/ { on = 1; print; next } on && /^  [a-z-]+:$/ { exit } on' "$ci")"
in_job() { grep -qF -- "$1" <<<"$job"; }
not_in_job() { ! grep -qE -- "$1" <<<"$job"; }
check "there is a speed job" test -n "$job"
check "it runs on pull requests only" in_job "if: github.event_name == 'pull_request'"
check "on its own, next to the other jobs" not_in_job '^    needs:'
check "with the whole history, for the base and the release tags" in_job "fetch-depth: 0"
check "it measures against the base of the merge commit" in_job 'scripts/check-speed.sh measure HEAD^1'
check "it judges what it measured" in_job 'scripts/check-speed.sh judge "$RUNNER_TEMP/speed"'
check "the label is read as it is now, not as the event carried it" in_job 'gh api "repos/$GITHUB_REPOSITORY/issues/$PR/labels"'
check "before any code of the pull request is there" test "$(grep -n 'issues/$PR/labels' <<<"$job" | cut -d: -f1)" -lt "$(grep -n 'actions/checkout@' <<<"$job" | cut -d: -f1)"
check "with no right to write" in_job "pull-requests: read"
check "the label lets a slowdown through" in_job 'scripts/check-speed.sh judge --allow-slower "$RUNNER_TEMP/speed"'
check "only when it is there" in_job 'if [ "$ALLOW" = true ]; then'
check "removing a label runs the check again" grep -qxF '    types: [opened, synchronize, reopened, unlabeled]' "$ci"

echo "the benchmark and what the script carries to older trees"
bench="$here/../cmd/galaxio/report_bench_test.go"
support="$here/../internal/report/reporttest"
used="$(grep -oE 'reporttest\.[A-Za-z0-9_]+' "$bench" | sort -u | cut -d. -f2)"
check "the benchmark uses the support package" test -n "$used"
for name in $used; do
  check "$name is declared in a file the script copies" grep -qE "^func $name\(" "$support/binary.go" "$support/replay.go"
done

printf '\n%d passed, %d failed\n' "$pass" "$fail"
[ "$fail" -eq 0 ]
