#!/bin/bash
# Regenerates the golden iCalendar files the holiday-feed service is tested
# against, from a locally running hebcal-web download server:
#
#   (cd ../hebcal-web && npm run dev:download)          # port 8081
#   tools/ics-goldens.sh [http://localhost:8081]
#
# Each line of internal/service/ical/testdata/cases.tsv is a name and a URL.
# DTSTAMP is normalized, being the one line that differs on every request.
set -euo pipefail
base=${1:-http://localhost:8081}
dir=$(dirname "$0")/../internal/service/ical/testdata
mkdir -p "$dir/golden"
rm -f "$dir"/golden/*.ics
while IFS=$'\t' read -r name url; do
  [ -n "$name" ] || continue
  curl -sS --fail "$base$url" |
    sed -E 's/^DTSTAMP:[0-9TZ]+/DTSTAMP:20261111T000000Z/' > "$dir/golden/$name.ics"
done < "$dir/cases.tsv"
echo "wrote $(ls "$dir/golden" | wc -l) goldens"
