#!/usr/bin/env bash
# Fail if any commit in a range carries an attribution or session trailer.
#
# Why this exists: a Signed-off-by naming an AI model shipped in this project
# while a hand-written check reported the branch clean. That check grepped for
# three specific strings — Co-Authored-By, Claude-Session, Generated with — and
# the trailer used a fourth label. The guard verified a list, not the property.
#
# So this matches the SHAPE of a trailer: a line in the message body of the form
# `Some-Key: value` that is not part of prose. Any new label is caught without
# this script being updated, which is the whole point.
#
# Usage: scripts/check-no-attribution.sh [range]   (default: main..HEAD)
set -uo pipefail
RANGE="${1:-main..HEAD}"

# Keys a conventional commit body legitimately uses. Everything else that looks
# like a trailer is reported. Keep this list SHORT — a long allow-list is how
# the previous guard failed.
ALLOW='^(BREAKING[ -]CHANGE|Refs|Fixes|Closes|Reverts|See-also|Revert)$'

found=0
for sha in $(git rev-list "$RANGE"); do
  # Trailers live in the last paragraph; scan the whole body rather than
  # guessing where it starts, then filter to trailer-shaped lines.
  while IFS= read -r line; do
    key="${line%%:*}"
    # A trailer key is a single token, no spaces, hyphen-separated.
    case "$key" in *" "*) continue;; esac
    [[ "$key" =~ ^[A-Za-z][A-Za-z-]*$ ]] || continue
    [[ "$key" =~ $ALLOW ]] && continue
    printf 'ATTRIBUTION TRAILER  %s  %s\n' "$(git rev-parse --short "$sha")" "$line"
    found=1
  # Scan ONLY THE LAST PARAGRAPH. Git trailers live there by definition, and
  # two false positives proved that anything wider is useless here: the SUBJECT
  # line is Key: value shaped ("test: add x"), and so is any prose sentence that
  # happens to begin a wrapped line with a word and a colon — the commit adding
  # this guard tripped on its own body text. A guard that fires on ordinary
  # prose gets switched off, which is the same as not having one.
  done < <(git log -1 --format=%B "$sha" | awk 'BEGIN{RS=""} {p=$0} END{print p}' | grep -E '^[A-Za-z][A-Za-z-]*: .+$')
done

if [ "$found" -eq 0 ]; then
  echo "no attribution trailers in $RANGE"
else
  echo
  echo "Each line above is a trailer-shaped line that is not an allowed key."
  echo "Amend the commit message. Do not widen the allow-list to pass."
  exit 1
fi
