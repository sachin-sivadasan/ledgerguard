#!/usr/bin/env bash
# Resolve every `file.ext:line` citation in a document and print what is actually
# on that line, so a human or an agent can see whether the citation means what the
# prose claims.
#
# Why this exists: the derivations workflow already had a "citation diff" that
# compared the set of citations before and after an edit and failed if any were
# LOST. Two review rounds ran it and passed. A /review-pr sweep then found roughly
# a dozen citations in the same document pointing at comments, log fields and
# blank lines — because the diff checked PRESENCE and never ACCURACY. A guard that
# verifies the wrong property is worse than none: it reports success.
#
# Usage: scripts/verify-citations.sh docs/derivations/mutual-exclusion.md [repo-root]
set -uo pipefail

DOC="${1:?usage: verify-citations.sh <doc> [repo-root]}"
ROOT="${2:-$(cd "$(dirname "$0")/.." && pwd)}"

[ -f "$DOC" ] || { echo "no such document: $DOC" >&2; exit 2; }

missing=0; resolved=0; suspicious=0

grep -oE '[A-Za-z0-9_./-]+\.(go|sql|yml|yaml|puml|md):[0-9]+(-[0-9]+)?' "$DOC" \
| sort -u \
| while IFS= read -r cite; do
    file="${cite%%:*}"; lines="${cite##*:}"; start="${lines%%-*}"

    # Citations are written relative to the repo, to backend/, or bare.
    path=""
    for cand in "$ROOT/$file" "$ROOT/backend/$file"; do
      [ -f "$cand" ] && { path="$cand"; break; }
    done
    if [ -z "$path" ]; then
      path=$(find "$ROOT" -name "$(basename "$file")" -not -path '*/.git/*' \
             -not -path '*/node_modules/*' -not -path '*/vendor/*' 2>/dev/null | head -1)
    fi

    if [ -z "$path" ] || [ ! -f "$path" ]; then
      printf 'MISSING  %-46s (no such file)\n' "$cite"; continue
    fi

    text=$(sed -n "${start}p" "$path" | sed 's/^[[:space:]]*//' | cut -c1-72)

    # A citation landing on a comment, a blank line, or a closing brace is
    # usually pointing one construct away from what the prose means. Not proof
    # of an error — a step may legitimately cite a doc comment — so these are
    # flagged for a human to read, not failed.
    case "$text" in
      ""|"//"*|"--"*|"#"*|"}"|");"|"*/"|"/*"*)
        printf 'SUSPECT  %-46s | %s\n' "$cite" "${text:-<blank line>}" ;;
      *)
        printf 'ok       %-46s | %s\n' "$cite" "$text" ;;
    esac
  done

echo
echo "Read every SUSPECT line: the citation resolves, but it lands on a comment,"
echo "a blank line or a brace — which is what a citation one construct off looks"
echo "like. MISSING is always wrong. 'ok' only means the line holds code."
