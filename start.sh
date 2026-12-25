#!/bin/sh
# Builds Refill, starts it and opens the page. Ctrl-C stops it.
cd "$(dirname "$0")" || exit 1
go build -o bin/refill . || exit 1
(
  i=0
  until curl -s -o /dev/null http://127.0.0.1:8790/api/state; do
    i=$((i + 1)); [ $i -gt 240 ] && exit; sleep 0.5
  done
  open -a "Google Chrome" http://127.0.0.1:8790 2>/dev/null || open http://127.0.0.1:8790
) &
exec ./bin/refill "$@"
