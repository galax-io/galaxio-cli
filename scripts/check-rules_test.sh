#!/usr/bin/env bash
#
# check-rules_test.sh — tests for scripts/check-rules.sh.
#
# Hermetic: each case builds a small repository and runs the script in it. What is under test is the
# form of the rules files: AGENTS.md speaks of its own repository only, whole and short enough for every
# harness; CLAUDE.md brings it to Claude Code; the constitution has its sections; .ai-sdlc/verification.yaml
# names the image and the commands of the repository.

set -uo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
script="$here/check-rules.sh"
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

new_repo() { # name — a repository whose rules files have the form; sets $d
  d="$tmp/$1"
  mkdir -p "$d/.specify/memory" "$d/.ai-sdlc"
  printf '@AGENTS.md\n' >"$d/CLAUDE.md"
  {
    printf '# demo — Agent Guide\n\nWhat it is.\n\n## Role\n\nr\n\n## Stack\n\ns\n\n'
    printf '## Structure\n\ns\n\n## Test Model\n\nt\n\n## Boundaries\n\nb\n'
  } >"$d/AGENTS.md"
  printf '# demo Constitution\n\n## Core Principles\n\n### I. One\n\np\n\n## Governance\n\ng\n' \
    >"$d/.specify/memory/constitution.md"
  verification 'image: golang:1.27-bookworm' 'install: go mod download' 'verification:' \
    '  build: go build ./...' '  test: go test ./...'
}
verification() { printf '%s\n' "$@" >"$d/.ai-sdlc/verification.yaml"; } # lines — the file of commands in $d
run() {
  out="$(cd "$d" && bash "$script" 2>&1)"
  rc=$?
}
passes() { # description
  run
  if [ "$rc" = 0 ]; then ok "$1"; else bad "$1" "rc=$rc: $out"; fi
}
fails() { # description, the line it must print
  run
  if [ "$rc" = 1 ] && grep -qxF -- "$2" <<<"$out"; then ok "$1"; else bad "$1" "rc=$rc, wanted '$2': $out"; fi
}

echo "check-rules.sh"

new_repo form
passes "files of the form pass"

new_repo own-sections
printf '\n## Architecture\n\na\n\n## Release\n\nhow it is tagged\n\n## Labels we use\n\nours\n' >>"$d/AGENTS.md"
passes "sections of the repository's own are allowed"

new_repo no-agents
rm "$d/AGENTS.md"
fails "a missing AGENTS.md is found" "MISSING AGENTS.md"

for section in Role Stack Structure "Test Model" Boundaries; do
  new_repo "no-${section// /-}"
  sed "s/^## $section\$/## Other/" "$d/AGENTS.md" >"$d/new" && mv "$d/new" "$d/AGENTS.md"
  fails "a missing section '$section' is found" "MISSING AGENTS.md: ## $section"
done

new_repo old-form
rm "$d/.ai-sdlc/verification.yaml"
printf '\n## Commands\n\n```bash\n# test go test ./...\n```\n' >>"$d/AGENTS.md"
fails "commands in AGENTS.md and no file for them: the old form is refused" "MISSING .ai-sdlc/verification.yaml"

file=.ai-sdlc/verification.yaml
no_command="MISSING $file: a build or test command under verification"
new_repo no-file
rm "$d/$file"
fails "a missing file of commands is found" "MISSING $file"
new_repo commands-section
printf '\n## Commands\n\nhow to run it\n' >>"$d/AGENTS.md"
fails "a section of commands in AGENTS.md is found" "LINT AGENTS.md: ## Commands; the commands are in $file"

new_repo only-image
verification 'image: buildpack-deps:bookworm-scm'
passes "a file with an image and no verification block passes"
new_repo no-image
verification 'verification:' '  test: go test ./...'
fails "a file with no image is found" "MISSING $file: image"
for empty in 'image:' 'image: ""' "image: ''" 'image: # to fill' 'image: ""  # to fill' 'image: ~' 'image: null' \
  'image: "" ' 'image: null ' 'image: ~ ' 'image: "   "' "image: ' '" $'image: ""\t# to fill' \
  $'image:\n  ""' $'image:\n  null' $'image:\n  ~  # to fill'; do
  new_repo empty-image
  verification "$empty" 'verification:' '  test: go test ./...'
  fails "an empty image is no image: $empty" "MISSING $file: image"
done
for list in $'image:\n  - golang:1.27-bookworm' $'image:\n- golang:1.27-bookworm' 'image: [golang:1.27-bookworm]' \
  $'image:\n  [golang:1.27-bookworm]' $'image:\n  name:\n    golang:1.27-bookworm' $'image:\n  - golang:1.27-bookworm\n    more'; do
  new_repo list-image
  verification "$list" 'verification:' '  test: go test ./...'
  fails "a list is no image: ${list//$'\n'/ | }" "MISSING $file: image"
done
new_repo nested-image
verification 'harnesses:' '  image: golang:1.27-bookworm' 'verification:' '  test: go test ./...'
fails "an image inside another block is no image of the repository" "MISSING $file: image"
new_repo text-image
verification 'install: |' '  image: golang:1.27-bookworm' 'verification:' '  test: go test ./...'
fails "an image in the text of a command is no image of the repository" "MISSING $file: image"

for none in 'verification:' 'verification: # to fill' $'verification:\n  build:\n  test: ""' $'verification:\n  tests: go test ./...' \
  $'verification:\n  test: "" ' $'verification:\n  test: "  "' $'verification:\n  test:\n    - go test ./...' $'verification:\n  test: [go, test]' \
  $'verification:\n  test:\n    ""' $'verification:\n  test:\n    more:\n      go test ./...' \
  $'verification:\n  build: |\n  test: >-' $'verification:\nbuild: go build ./...' $'verification:\n  more:\n    test: go test ./...'; do
  new_repo no-command
  verification 'image: golang:1.27-bookworm' "$none"
  fails "a verification block with no command is found: ${none//$'\n'/ | }" "$no_command"
done
new_repo one-line
verification 'image: golang:1.27-bookworm' 'verification: { test: go test }'
fails "a verification block written in one line is not read" "$no_command"
new_repo only-build
verification 'image: golang:1.27-bookworm' 'verification:' '  build: go build ./...'
passes "a build command alone is enough"
new_repo only-test
verification 'image: golang:1.27-bookworm' 'verification:' '  test: go test ./...'
passes "a test command alone is enough"
new_repo block-text
verification 'image: golang:1.27-bookworm' 'verification:' '  test: |' '    go vet ./...' '    lint: this is text' '    go test ./...'
passes "a command of several lines is a command, and its text is not read as keys"
new_repo dash-text
verification 'image: golang:1.27-bookworm' 'verification:' '  test: |' '    - this is text'
passes "a line of a command's text may begin with a dash"
new_repo next-line
verification 'image:' '  golang:1.27-bookworm  ' 'verification:' '  test: go test ./... '
passes "a value on the next line and spaces after a value are allowed"
new_repo comments-quotes
verification '# what runs here' '---' '"image": "golang:1.27-bookworm" # the image' '' 'verification: # the commands' \
  '  # the suite' "  'test': 'go test ./... # all'  # every package" '' 'harnesses:' '  claude-code:' '    version: 2.1.353'
passes "comments, quotes and other keys are allowed"
for key in lint format; do
  new_repo "verification-$key"
  verification 'image: golang:1.27-bookworm' 'verification:' '  test: go test ./...' "  $key: gofmt -l ."
  fails "verification.$key is found" "LINT $file: verification.$key; linters and formatters run in lefthook.yml and in CI"
done

for lint in '  lint: [golangci-lint, run]' $'  lint:\n    - golangci-lint run' '  lint: ""' '  lint:'; do
  new_repo verification-lint-form
  verification 'image: golang:1.27-bookworm' 'verification:' '  test: go test ./...' "$lint"
  fails "verification.lint is found whatever its value: ${lint//$'\n'/ | }" "LINT $file: verification.lint; linters and formatters run in lefthook.yml and in CI"
done

new_repo size-limit
printf '%*s' "$((24000 - $(wc -c <"$d/AGENTS.md")))" '' >>"$d/AGENTS.md"
passes "AGENTS.md of 24000 bytes passes"
printf 'x' >>"$d/AGENTS.md"
fails "AGENTS.md over 24000 bytes is found" "TOO LONG AGENTS.md: 24001 bytes, the limit is 24000"

for section in Milestones "Feature milestones" Labels "Task number" "Commits & PRs" "Agents & Models" "Release Process"; do
  new_repo "process-${section// /-}"
  printf '\n## %s (ALWAYS)\n\nthe organization process\n' "$section" >>"$d/AGENTS.md"
  fails "the organization's section '$section' is found" "PROCESS AGENTS.md: ## $section"
done
new_repo process-bare
printf '\n## Commits & PRs\n\nthe organization process\n' >>"$d/AGENTS.md"
fails "it is found without (ALWAYS) too" "PROCESS AGENTS.md: ## Commits & PRs"

new_repo no-claude
rm "$d/CLAUDE.md"
fails "a missing CLAUDE.md is found" "MISSING CLAUDE.md"
new_repo claude-no-import
printf '# Rules of its own\n' >"$d/CLAUDE.md"
fails "a CLAUDE.md that does not bring in AGENTS.md is found" "MISSING CLAUDE.md: the line @AGENTS.md"

new_repo no-constitution
rm "$d/.specify/memory/constitution.md"
fails "a missing constitution is found" "MISSING .specify/memory/constitution.md"
for section in "Core Principles" Governance; do
  new_repo "constitution-${section// /-}"
  sed "s/^## $section\$/## Other/" "$d/.specify/memory/constitution.md" >"$d/new" && mv "$d/new" "$d/.specify/memory/constitution.md"
  fails "a constitution without '$section' is found" "MISSING .specify/memory/constitution.md: ## $section"
done

new_repo all
printf '## Labels (ALWAYS)\n' >"$d/AGENTS.md"
rm "$d/CLAUDE.md" "$d/.ai-sdlc/verification.yaml"
run
if [ "$rc" = 1 ] && [ "$(grep -cE '^(MISSING|PROCESS) ' <<<"$out")" = 8 ]; then
  ok "every problem is named in one run"
else
  bad "every problem is named in one run" "$out"
fi

new_repo subdir
mkdir -p "$d/a/b" && git -C "$d" init -q
out="$(cd "$d/a/b" && bash "$script" 2>&1)"
rc=$?
if [ "$rc" = 0 ]; then ok "it runs from anywhere in the repository"; else bad "it runs from anywhere in the repository" "rc=$rc: $out"; fi

printf '\n%d passed, %d failed\n' "$pass" "$fail"
[ "$fail" -eq 0 ]
