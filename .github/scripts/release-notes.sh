#!/bin/sh
# Prints the CHANGELOG.md section for a version (given as 0.1.1 or v0.1.1), without its
# heading: everything up to the next "## [" heading or the link definitions at the end.
# Fails if the section is missing or empty, so a release can't go out without notes.
set -eu
version="${1#v}"
notes=$(awk -v heading="## [$version]" '
  index($0, heading) == 1 { found = 1; next }
  found && (/^## \[/ || /^\[[^]]+\]: /) { exit }
  found { print }
' "${2:-CHANGELOG.md}")
if ! printf '%s' "$notes" | grep -q '[^[:space:]]'; then
  echo "CHANGELOG.md has no notes for $version" >&2
  exit 1
fi
printf '%s\n' "$notes"
