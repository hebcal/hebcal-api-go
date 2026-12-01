#!/bin/bash
# Regenerates the golden /shabbat widgets (cfg=i, i2, j) the handler tests
# compare against, from a hebcal-web www server running over this
# repository's test databases (internal/handler/testdata/*.sqlite3, which
# have fewer cities and different spellings than the full ones):
#
#   cp internal/handler/testdata/*.sqlite3 ../hebcal-web/   # move theirs aside first
#   (cd ../hebcal-web && node src/app-www.js)
#   tools/shabbat-widget-goldens.sh [http://localhost:8080]
#
# Each line of testdata/shabbat-widget/cases.tsv is a name, a Referer ("-"
# for none) and a URL with a pinned date. hebcal-web no longer serves these
# formats; this records what it served before they moved here.
set -euo pipefail
base=${1:-http://localhost:8080}
dir=$(dirname "$0")/../internal/handler/testdata/shabbat-widget
rm -f "$dir"/*.html "$dir"/*.js
while IFS=$'\t' read -r name ref url; do
  [ -n "$name" ] || continue
  ext=html
  case "$url" in *cfg=j*) ext=js ;; esac
  args=()
  [ "$ref" = "-" ] || args=(-H "Referer: $ref")
  curl -sS --fail "${args[@]}" "$base$url" > "$dir/$name.$ext"
done < "$dir/cases.tsv"
echo "wrote $(ls "$dir"/*.html "$dir"/*.js | wc -l) files"
