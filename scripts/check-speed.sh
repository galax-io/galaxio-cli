#!/usr/bin/env bash
#
# check-speed.sh — measure how fast this checkout reports on a run against another commit and
# against the last release, and decide whether the change may merge. Run
# `scripts/check-speed.sh --help` for full usage.

set -euo pipefail

# awk takes the decimal point from the locale: under a Russian one 455.2 reads as 455.
export LC_ALL=C

# What a slowdown is. Constants, not options: they are weakened only by a change a reviewer sees.
readonly LIMIT=15
readonly ROUNDS=6
readonly ITERATIONS=2x

# The benchmark, and what it needs from this checkout when it is built with older sources.
readonly PACKAGE=cmd/galaxio
readonly BENCH_FILE=cmd/galaxio/report_bench_test.go
readonly SUPPORT=internal/report/reporttest
readonly SUPPORT_FILES="binary.go replay.go"
readonly RECORDING=internal/report/testdata/corpus/gatling/3.12.0/simulation.log
readonly BENCHMARKS="BenchmarkReport/text-print BenchmarkReport/text-export BenchmarkReport/binary-print BenchmarkReport/binary-export"

usage() {
  cat <<'USAGE'
check-speed.sh — hold a change to the speed of `galaxio report` on its base.

All versions are measured on one machine, in turns, by the benchmark of this checkout and on
its logs. Six rounds each; the medians are compared.

  time, allocations and bytes grew by 15% or less  -> pass
  any of them grew by more than 15%                -> fail, naming the benchmark
  the benchmark does not build or run on the base,
  and does on this checkout                        -> fail: there is nothing to compare with
  either of the two, with --allow-slower           -> pass, still naming it
  the benchmark does not build or run on this
  checkout                                         -> exit 2, with --allow-slower too
  a measurement is missing or unreadable           -> exit 2, with --allow-slower too: the check
                                                      did not happen

The last release is shown next to the base and never decides: what grew since it in steps too
small to fail a pull request is visible there.

Usage:
  scripts/check-speed.sh measure <base> <out-dir>
  scripts/check-speed.sh judge [--allow-slower] <out-dir>

  <base>          the commit or branch to compare with
  <out-dir>       where measure writes the runs and judge reads them
  --allow-slower  the pull request carries the `slower` label: the slowdown is deliberate

The last release is the highest vX.Y.Z tag of the repository.

To compare your branch with main:
  d="$(mktemp -d)"
  scripts/check-speed.sh measure origin/main "$d" && scripts/check-speed.sh judge "$d"

judge writes a table to $GITHUB_STEP_SUMMARY when that is set.

Exit: 0 may merge, or measured | 1 must not merge | 2 usage error, or the check did not happen.
USAGE
}

# die <reason> — the check did not happen.
die() {
  echo "check-speed: $*" >&2
  exit 2
}

misused() {
  echo "check-speed: $*" >&2
  usage >&2
  exit 2
}

# work holds the trees of the base and the release and every binary while measure runs.
work=""
cleanup() {
  [ -n "$work" ] || return 0
  local tree
  for tree in "$work/base" "$work/release"; do
    git worktree remove --force "$tree" >/dev/null 2>&1 || true
  done
  rm -rf "$work"
}

# build <tree> <binary> — the package of that tree with the benchmark and no other test, so that
# the tests of this checkout need not build on older sources.
build() {
  local tree=$1 binary=$2 files
  (
    cd "$tree/$PACKAGE" || exit
    files="$(GOWORK=off go list -f '{{join .GoFiles " "}}' .)" || exit
    # shellcheck disable=SC2086
    GOWORK=off go test -c -o "$binary" $files "$(basename "$BENCH_FILE")"
  )
}

# prepare <commit> <tree> <root> — the sources of that commit, with the benchmark, the files of its
# support package and its recording taken from this checkout. No other file of the package is
# kept: what else it holds follows the parsec of this checkout, not of that commit.
prepare() {
  local commit=$1 tree=$2 root=$3 file
  git -c core.hooksPath=/dev/null worktree add --quiet --detach "$tree" "$commit" >&2 || return 1
  rm -rf "${tree:?}/$SUPPORT" || return 1
  mkdir -p "$tree/$PACKAGE" "$tree/$SUPPORT" "$tree/$(dirname "$RECORDING")" || return 1
  for file in $SUPPORT_FILES; do
    cp "$root/$SUPPORT/$file" "$tree/$SUPPORT/$file" || return 1
  done
  cp "$root/$BENCH_FILE" "$tree/$BENCH_FILE" || return 1
  cp "$root/$RECORDING" "$tree/$RECORDING"
}

# run_once <tree> <binary> <benchtime> — one run of that binary, from inside its own package:
# the benchmark reads the recording by a relative path.
run_once() {
  (cd "$1/$PACKAGE" && "$2" -test.run '^$' -test.bench '^BenchmarkReport$' -test.benchmem -test.benchtime "$3")
}

# try <side> <tree> — builds that side and runs each benchmark once; the output is in error.txt.
try() {
  build "$2" "$work/$1.test" >"$work/error.txt" 2>&1 &&
    run_once "$2" "$work/$1.test" 1x >"$work/error.txt" 2>&1
}

# latest_release — the highest vX.Y.Z tag, or nothing.
latest_release() {
  git tag --list 'v*' --sort=-v:refname | awk '/^v[0-9]+\.[0-9]+\.[0-9]+$/ && !seen { print; seen = 1 }'
}

# measure <base> <out-dir> — the runs of every version, or why one has none. This checkout
# proves that the benchmark runs before the base is tried: what fails on both is not the base's
# fault, and the label must not let it through.
measure() {
  [ $# -eq 2 ] || misused "measure takes a base and a directory"
  local base=$1 out=$2 root release side round order measured=""

  root="$(git rev-parse --show-toplevel)" || die "not in a git repository"
  mkdir -p "$out" || die "cannot make the directory for the runs"
  out="$(cd "$out" && pwd)" || die "cannot enter the directory for the runs"
  rm -f "$out/base.txt" "$out/head.txt" "$out/release.txt" "$out/release-name.txt" \
    "$out/base-failed.txt" "$out/release-failed.txt"

  git rev-parse --verify --quiet "$base^{commit}" >/dev/null || die "no commit $base to compare with"
  trap cleanup EXIT
  work="$(mktemp -d)" || die "cannot make a temporary directory"

  if ! try head "$root"; then
    tail -n 20 "$work/error.txt" >&2
    die "the benchmark of this checkout does not build or run"
  fi

  prepare "$base" "$work/base" "$root" || die "cannot prepare the sources of $base"
  if ! try base "$work/base"; then
    mv "$work/error.txt" "$out/base-failed.txt"
    echo "check-speed: the benchmark of this checkout does not build or run on $base"
    return 0
  fi

  release="$(latest_release)"
  if [ -z "$release" ]; then
    echo "there is no release tag" >"$out/release-failed.txt"
  else
    echo "$release" >"$out/release-name.txt"
    if prepare "$release" "$work/release" "$root" >"$work/error.txt" 2>&1 &&
      build "$work/release" "$work/release.test" >>"$work/error.txt" 2>&1; then
      measured=$release
    else
      tail -n 20 "$work/error.txt" >"$out/release-failed.txt"
      echo "check-speed: $release is not measured: the benchmark of this checkout cannot be built on it"
    fi
  fi

  for ((round = 1; round <= ROUNDS; round++)); do
    order="base head release"
    [ $((round % 2)) -eq 1 ] || order="release head base"
    for side in $order; do
      case "$side" in
        head) run_once "$root" "$work/head.test" "$ITERATIONS" >>"$out/head.txt" 2>&1 || failed head "$out" ;;
        base) run_once "$work/base" "$work/base.test" "$ITERATIONS" >>"$out/base.txt" 2>&1 || failed base "$out" ;;
        release)
          [ -n "$measured" ] || continue
          run_once "$work/release" "$work/release.test" "$ITERATIONS" >>"$out/release.txt" 2>&1 ||
            tail -n 20 "$out/release.txt" >"$out/release-failed.txt"
          ;;
      esac
    done
  done
  echo "check-speed: measured against $base${measured:+ and $measured}, $ROUNDS rounds"
}

# failed <side> <out-dir> — a benchmark that stopped in the middle of the measurement.
failed() {
  tail -n 20 "$2/$1.txt" >&2
  [ "$1" = head ] || die "the benchmark of the base failed"
  die "the benchmark of this checkout failed"
}

# note — stdin to the job summary, when there is one.
note() {
  if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
    cat >>"$GITHUB_STEP_SUMMARY"
  else
    cat >/dev/null
  fi
}

# quote <file> — that file to the output and, fenced, to the job summary.
quote() {
  printf '%s\n' "$(sed 's/^/  /' "$1")"
  # shellcheck disable=SC2016
  printf '\n```text\n%s\n```\n' "$(cat "$1")" | note
}

# advice — what the author of a slower change does next.
advice() {
  cat >&2 <<'MSG'
check-speed: to repeat the comparison on your machine:
  d="$(mktemp -d)"
  scripts/check-speed.sh measure origin/main "$d" && scripts/check-speed.sh judge "$d"
If the slowdown is deliberate, say why in the description of the pull request, label it `slower`
and run the speed job again.
MSG
}

# compare <old.txt> <head.txt> <strict> — one line per benchmark, its fields separated by "|":
# name; then the old value, the new one and the growth of the time in ms, of the allocations and of
# the MiB; then the verdict. Strict: fails, naming the reason, unless both files have exactly
# $ROUNDS readable runs of each benchmark and no other. Not strict: a benchmark the old file has no
# $ROUNDS runs of is "name|n/a". Growth is compared in whole numbers: in floating point 115 is more
# than 100 * 1.15.
compare() {
  local dir
  dir="$(cd "$(dirname "$1")" && pwd)" || return 2
  awk -v want="$BENCHMARKS" -v rounds="$ROUNDS" -v limit="$LIMIT" -v strict="$3" '
    function refuse(why) { print "check-speed: " why > "/dev/stderr"; refused = 1; exit 2 }
    function value(unit, least,    i) {
      for (i = 4; i <= NF; i++) if ($i == unit) break
      if (i > NF) refuse(file ": a run of " name " has no " unit)
      if ($(i - 1) !~ /^[0-9]+(\.[0-9]+)?$/) refuse(file ": a run of " name " has " $(i - 1) " for " unit)
      if (least == "positive" && $(i - 1) + 0 == 0) refuse(file ": a run of " name " has " $(i - 1) " for " unit)
      return $(i - 1) + 0
    }
    function median(side, name, unit,    n, i, j, v, s) {
      n = runs[side, name]
      for (i = 1; i <= n; i++) {
        v = seen[side, name, unit, i]
        for (j = i - 1; j > 0 && s[j] > v; j--) s[j + 1] = s[j]
        s[j + 1] = v
      }
      return n % 2 ? s[(n + 1) / 2] : (s[n / 2] + s[n / 2 + 1]) / 2
    }
    function over(new, old) { return new * 100 > old * (100 + limit) }
    function growth(new, old) {
      if (old == 0) return new == 0 ? "+0.0%" : "new"
      return sprintf("%+.1f%%", (new / old - 1) * 100)
    }
    function ms(v) { return sprintf("%.0f", v / 1000000) }
    function mib(v) { return sprintf("%.1f", v / 1048576) }
    BEGIN {
      total = split(want, names, " ")
      for (i = 1; i <= total; i++) wanted[names[i]] = 1
    }
    FNR == 1 { side++; file = FILENAME; sub(/.*\//, "", file) }
    /^Benchmark/ {
      name = $1
      sub(/-[0-9]+$/, "", name)
      if (!strict && !/ ns\/op/) next
      if (!(name in wanted)) refuse(file ": " name " is not a benchmark of this check")
      r = ++runs[side, name]
      seen[side, name, "time", r] = value("ns/op", "positive")
      seen[side, name, "allocs", r] = value("allocs/op", "zero")
      seen[side, name, "bytes", r] = value("B/op", "zero")
    }
    END {
      if (refused) exit 2
      for (i = 1; i <= total; i++) {
        name = names[i]
        for (s = 1; s <= 2; s++) {
          if (runs[s, name] == rounds) continue
          if (strict) refuse((s == 1 ? "base.txt" : "head.txt") ": " name " ran " runs[s, name] + 0 " times, not " rounds)
        }
        if (runs[1, name] != rounds) { print name "|n/a"; continue }
        ot = median(1, name, "time"); nt = median(2, name, "time")
        oa = median(1, name, "allocs"); na = median(2, name, "allocs")
        ob = median(1, name, "bytes"); nb = median(2, name, "bytes")
        what = ""
        if (over(nt, ot)) what = "slower"
        if (over(na, oa)) what = what (what == "" ? "" : ", ") "more allocations"
        if (over(nb, ob)) what = what (what == "" ? "" : ", ") "more bytes"
        verdict = what == "" ? "ok" : what " than the " limit "% limit"
        printf "%s|%s|%s|%s|%.0f|%.0f|%s|%s|%s|%s|%s\n", name, ms(ot), ms(nt), growth(nt, ot), oa, na,
          growth(na, oa), mib(ob), mib(nb), growth(nb, ob), verdict
      }
    }
  ' "$dir/$(basename "$1")" "$dir/$(basename "$2")"
}

# lines <verdicts> — the rows of compare on stdin as text, with their verdicts or without.
lines() {
  awk -F'|' -v verdicts="$1" '
    NF == 2 { print $1 ": " $2; next }
    {
      printf "%s: time %s -> %s ms (%s), allocations %s -> %s (%s), %s -> %s MiB (%s)%s\n",
        $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, verdicts ? ": " $11 : ""
    }'
}

# table <verdicts> — the same rows as a table of the job summary.
table() {
  awk -F'|' -v verdicts="$1" '
    BEGIN {
      print "| Benchmark | Time, ms | Allocations | MiB |" (verdicts ? " |" : "")
      print "|---|---|---|---|" (verdicts ? "---|" : "")
    }
    NF == 2 { print "| " $1 " | " $2 " | " $2 " | " $2 " |" (verdicts ? " |" : ""); next }
    {
      printf "| %s | %s -> %s (%s) | %s -> %s (%s) | %s -> %s (%s) |%s\n",
        $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, verdicts ? " " $11 " |" : ""
    }'
}

# unmeasured <release> <out-dir> — why there is nothing to show against the release.
unmeasured() {
  echo "check-speed: $1 is not measured"
  printf '\n%s is not measured.\n' "$1" | note
  [ ! -s "$2/release-failed.txt" ] || quote "$2/release-failed.txt"
}

# against_release <out-dir> — this checkout next to the last release. It never decides: whatever is
# wrong with the set of the release is only said.
against_release() {
  local dir=$1 release="the last release" rows
  [ ! -s "$dir/release-name.txt" ] || release="$(cat "$dir/release-name.txt")"

  if [ ! -s "$dir/release.txt" ] || ! rows="$(compare "$dir/release.txt" "$dir/head.txt" 0)" ||
    ! grep -qv '|n/a$' <<<"$rows"; then
    unmeasured "$release" "$dir"
    return 0
  fi
  echo "check-speed: against $release, for information:"
  lines 0 <<<"$rows"
  {
    printf '\nAgainst %s, for information; it never fails a pull request.\n\n' "$release"
    table 0 <<<"$rows"
  } | note
  [ ! -s "$dir/release-failed.txt" ] || quote "$dir/release-failed.txt"
}

# judge_unmeasured <out-dir> <allow> — the answer when the base could not be measured.
judge_unmeasured() {
  local error="$1/base-failed.txt" allow=$2
  local why="the base cannot be measured: the benchmark of this change does not build or run on it"

  [ -s "$error" ] || die "base-failed.txt is empty: it must hold the error"
  if [ -e "$1/base.txt" ] || [ -e "$1/head.txt" ]; then
    die "base-failed.txt stands next to measurements: the set is from two runs"
  fi

  echo "check-speed: $why:"
  printf '**speed:** %s.\n' "$why" | note
  quote "$error"
  if [ "$allow" = 1 ]; then
    echo "check-speed: allowed: the pull request is labelled slower"
    printf '\nThis is allowed: the pull request is labelled slower.\n' | note
    return 0
  fi
  advice
  return 1
}

judge() {
  local allow=0
  while [ $# -gt 0 ]; do
    case "$1" in
      --allow-slower) allow=1 ;;
      -*) misused "unknown option $1" ;;
      *) break ;;
    esac
    shift
  done
  [ $# -eq 1 ] || misused "judge takes a directory"

  local dir=$1 rows verdict over=0 f
  if [ -e "$dir/base-failed.txt" ]; then
    judge_unmeasured "$dir" "$allow"
    return
  fi

  for f in base head; do
    [ -s "$dir/$f.txt" ] || die "$dir/$f.txt is missing or empty"
  done
  rows="$(compare "$dir/base.txt" "$dir/head.txt" 1)" || exit 2

  verdict="no benchmark is over the $LIMIT% limit"
  if grep -qv '|ok$' <<<"$rows"; then
    over=1
    verdict="over the $LIMIT% limit"
    [ "$allow" = 0 ] || verdict="over the $LIMIT% limit, allowed: the pull request is labelled slower"
  fi

  echo "check-speed: against the base:"
  lines 1 <<<"$rows"
  {
    printf '**speed:** %s.\n\nAgainst the base; growth over %s%% fails.\n\n' "$verdict" "$LIMIT"
    table 1 <<<"$rows"
  } | note
  against_release "$dir"

  echo "check-speed: $verdict"
  if [ "$over" = 1 ] && [ "$allow" = 0 ]; then
    advice
    return 1
  fi
}

case "${1:-}" in
  judge)
    shift
    judge "$@"
    ;;
  measure)
    shift
    measure "$@"
    ;;
  -h | --help) usage ;;
  "") misused "no command" ;;
  *) misused "unknown command $1" ;;
esac
