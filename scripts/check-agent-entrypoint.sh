#!/usr/bin/env bash
set -euo pipefail

root=${1:-.}
paths=$(mktemp)
trap 'rm -f "$paths"' EXIT
git -C "$root" ls-files --cached -z > "$paths"
entry=$(git -C "$root" ls-files --stage -- AGENTS.md)
regular_entry=$'^100(644|755) [0-9a-f]+ 0\tAGENTS[.]md$'

failed=0
if [[ ! "$entry" =~ $regular_entry || ! -f "$root/AGENTS.md" || -L "$root/AGENTS.md" ]]; then
  printf 'FAIL: expected a tracked regular root AGENTS.md\n' >&2
  failed=1
fi

while IFS= read -r -d '' path; do
  case "$path" in
    AGENTS.md) continue ;;
    .cursor/rules|.cursor/rules/*|*/.cursor/rules|*/.cursor/rules/*|.clinerules/*|*/.clinerules/*)
      printf 'FAIL: competing agent rules: %s\n' "$path" >&2
      failed=1
      continue ;;
  esac
  case "${path##*/}" in
    AGENTS.md|AGENTS.override.md|CLAUDE.md|GEMINI.md|.cursorrules|.windsurfrules|.clinerules)
      printf 'FAIL: competing agent instructions: %s\n' "$path" >&2
      failed=1 ;;
  esac
done < "$paths"
exit "$failed"
