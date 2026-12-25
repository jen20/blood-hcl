#!/bin/bash
# Finds the largest nesting (up to 2^18) at which the program exits 0.
# Usage: depth.sh BIN parse|climb|eval|clone|drop STACK_KB
# Build BIN with: blood build s0.main --release -o BIN
bin=$1 mode=$2 kb=$3
ulimit -c 0
ulimit -s "$kb" || exit 1
ok() { timeout 2 "$bin" "$mode" "$1" >/dev/null 2>&1; }
lo=10 hi=262144
if ! ok "$lo"; then echo "$mode ${kb}KB: fails at $lo"; exit 1; fi
if ok "$hi"; then echo "$mode ${kb}KB: >= $hi"; exit; fi
while ((hi - lo > lo / 20 + 1)); do
  m=$(((lo + hi) / 2))
  if ok "$m"; then lo=$m; else hi=$m; fi
done
echo "$mode ${kb}KB: $lo"
