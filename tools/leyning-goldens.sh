#!/bin/sh
# Captures the TestLeyningGolden responses from a running hebcal-web (NODE,
# default http://127.0.0.1:8080), one file per line of cases.tsv. The "date" a
# body was rendered at is dropped, and the one "note2" (docs/torah-readings.md).
set -eu
NODE=${NODE:-http://127.0.0.1:8080}
cd "$(dirname "$0")/../internal/handler/testdata/leyning-api"
while read -r name query; do
	curl -sSf "$NODE/leyning?$query" | sed 's/^{"date":"[^"]*",/{/; s/"note2":"[^"]*",//' > "$name.json"
done < cases.tsv
