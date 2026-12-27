#!/bin/sh

# Generate static iCalendar and CSV files in the ical/ subdirectory

# hebcal-static-ical writes every calendar in staticcal.Feeds plus Kindness a
# Day; this script makes their .br and .gz copies with the brotli and gzip
# commands. `make install` puts it in /usr/local/bin, which cron's PATH does not
# include.
STATIC_ICAL=${STATIC_ICAL:-/usr/local/bin/hebcal-static-ical}

compress() {
    nice brotli --keep --best "$@" || exit 1
    nice gzip --keep --best "$@" || exit 1
}

mkdir -p ical || exit 1

# Start clean: brotli and gzip refuse to overwrite an earlier run's copies.
rm -f ical/*.br ical/*.gz ical/*.ics ical/*.csv

status=0
"$STATIC_ICAL" -quiet -dir ical || status=$?
if [ "$status" -ne 0 ]; then
    echo "gen-static-ical.sh: $STATIC_ICAL FAILED with status $status" >&2
    exit "$status"
fi

FILE="chabad-special-dates"
DOWNLOAD_URL="http://127.0.0.1:8082"
chabad_url_prefix="${DOWNLOAD_URL}/v3/01jmt1hef19p1hw6qn48k8p4z9/personal"
chabad_url_args="emoji=0&yrem=0&dl=1&years=12&title=Special+Dates+on+the+Chabad+Chassidic+Calendar"
curl --silent --show-error --fail -o "ical/${FILE}.ics" "${chabad_url_prefix}.ics?${chabad_url_args}" || exit 1
curl --silent --show-error --fail -o "ical/${FILE}.csv" "${chabad_url_prefix}.csv?${chabad_url_args}" || exit 1

for f in ical/*.ics ical/*.csv; do
    compress "$f"
done
