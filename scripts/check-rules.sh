#!/usr/bin/env bash
#
# check-rules.sh — the rules files of this repository have the form every repository shares.
#
# A harness reads them by itself in every call: Codex and agy read AGENTS.md, Claude Code reads
# CLAUDE.md, which brings AGENTS.md in. So AGENTS.md is there, speaks of this repository only, and is short
# enough to be read whole: agy cuts a longer one and loses its end. The image of the repository and the
# commands that build and test it are in .ai-sdlc/verification.yaml, and nowhere else; a repository of
# documents names its image alone.
#
#   MISSING   a file, a section of it, the image, or both commands of a verification block
#   LINT      a linter or a formatter among the commands, which run in the pre-commit hook and in CI, or a
#             section of commands in AGENTS.md
#   PROCESS   a section of the organization's process: it lives in galaxio-sdlc-backlog, not here
#   TOO LONG  AGENTS.md is over the limit
#
# Run from anywhere in the repository. It changes nothing.
#
# Exit: 0 the files have the form | 1 they do not.

set -uo pipefail

cd "$(git rev-parse --show-toplevel 2>/dev/null || pwd)" || exit 1
LIMIT=24000
CONSTITUTION=.specify/memory/constitution.md
VERIFICATION=.ai-sdlc/verification.yaml

problems=0
report() {
  printf '%s\n' "$1"
  problems=$((problems + 1))
}
sections() { # file, headings... — each heading is in the file
  local file="$1" section
  shift
  for section in "$@"; do
    grep -qxF -- "## $section" "$file" || report "MISSING $file: ## $section"
  done
}

# The keys of the file that have a value, one a line: `image`, `verification.test`. The block itself, and a linter or a
# formatter in it, are named whenever they are there. This reads the form, not all of YAML: a key stands on a line of its
# own, its value there or from the next line on; the text of a value that goes on over the next lines is no key, and an
# empty value, a list or a mapping is no value.
verification_keys() { # file
  awk '
    function valued(value) {
      return value !~ /^("[ \t]*"|\047[ \t]*\047|~|null)?([ \t]*#.*)?$/ && value !~ /^[\[{]/ && value !~ /^-( |$)/
    }
    function finish() { if (key != "" && (state == "filled" || key ~ /^verification\.(lint|format)$/)) print key; key = "" }
    function start(prefix, line,   name, value) {
      finish()
      if (line !~ /^("[^"]+"|\047[^\047]+\047|[^ "\047#:][^:]*):( |$)/) return
      name = value = line
      sub(/ *:( .*)?$/, "", name)
      gsub(/^["\047]|["\047]$/, "", name)
      sub(/^[^:]*: */, "", value)
      key = prefix name
      state = value ~ /^[|>]/ ? "text" : value ~ /^(#.*)?$/ ? "open" : valued(value) ? "filled" : "none"
    }
    { sub(/[ \t\r]+$/, "") }
    /^ *(#|$)/ || /^---/ { next }
    {
      match($0, /^ */)
      indent = RLENGTH
      line = substr($0, indent + 1)
    }
    indent == 0 && line !~ /^-( |$)/ {
      start("", line)
      block = (key == "verification")
      child = 0
      if (block) { print key; key = "" }
      next
    }
    block && child == 0 { child = indent }
    block && indent == child { start("verification.", line); next }
    state == "text" { state = "filled" }
    state == "open" { state = valued(line) && line !~ /^[^ ]+:( |$)/ ? "filled" : "none" }
    END { finish() }
  ' "$1"
}

if [ -f AGENTS.md ]; then
  sections AGENTS.md Role Stack Structure "Test Model" Boundaries
  grep -qxF -- '## Commands' AGENTS.md &&
    report "LINT AGENTS.md: ## Commands; the commands are in $VERIFICATION"
  for section in Milestones "Feature milestones" Labels "Task number" "Commits & PRs" "Agents & Models" "Release Process"; do
    grep -qE -- "^## $section( \(.*\))?\$" AGENTS.md && report "PROCESS AGENTS.md: ## $section"
  done
  size="$(wc -c <AGENTS.md | tr -d ' ')"
  [ "$size" -le "$LIMIT" ] || report "TOO LONG AGENTS.md: $size bytes, the limit is $LIMIT"
else
  report "MISSING AGENTS.md"
fi

if [ -f "$VERIFICATION" ]; then
  keys="$(verification_keys "$VERIFICATION")"
  has() { grep -qxF -- "$1" <<<"$keys"; }
  has image || report "MISSING $VERIFICATION: image"
  if has verification && ! has verification.build && ! has verification.test; then
    report "MISSING $VERIFICATION: a build or test command under verification"
  fi
  for key in lint format; do
    has "verification.$key" && report "LINT $VERIFICATION: verification.$key; linters and formatters run in lefthook.yml and in CI"
  done
else
  report "MISSING $VERIFICATION"
fi

if [ ! -f CLAUDE.md ]; then
  report "MISSING CLAUDE.md"
elif ! grep -qxF '@AGENTS.md' CLAUDE.md; then
  report "MISSING CLAUDE.md: the line @AGENTS.md"
fi

if [ -f "$CONSTITUTION" ]; then
  sections "$CONSTITUTION" "Core Principles" Governance
else
  report "MISSING $CONSTITUTION"
fi

if [ "$problems" -gt 0 ]; then
  echo "check-rules: $problems problem(s) in the rules files; the form is the template's, spec-kit-galaxio-bootstrap" >&2
  exit 1
fi
echo "check-rules: the rules files have the form"
