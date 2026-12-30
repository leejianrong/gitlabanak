#!/bin/sh
# Fails if the built UI is over the budget in ADR-0008: 1 MiB of files, 300 KiB gzipped.
# Usage: tools/webbudget.sh web/dist
set -eu
dir=${1:?usage: webbudget.sh <dist dir>}
raw=$(find "$dir" -type f -exec cat {} + | wc -c)
gz=$(find "$dir" -type f -exec gzip -c {} \; | wc -c)
echo "ui size: $((raw / 1024)) KiB, $((gz / 1024)) KiB gzipped"
[ "$raw" -le $((1024 * 1024)) ] || { echo "FAIL: the UI is over 1 MiB"; exit 1; }
[ "$gz" -le $((300 * 1024)) ] || { echo "FAIL: the UI is over 300 KiB gzipped"; exit 1; }
