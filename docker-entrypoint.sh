#!/bin/bash
set -euo pipefail

dispatcher migrate --force
import-duckdb

dispatcher schedule:work &
dispatcher &
trap 'kill -TERM $(jobs -p) 2>/dev/null || true' TERM INT

status=0
wait -n || status=$?
kill -TERM $(jobs -p) 2>/dev/null || true
wait || true
exit "$status"
