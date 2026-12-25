#!/bin/bash
# Makes sure that no operation uses more stack for deeper input.
# Usage: depth.sh BIN [DEPTH] [STACK_KB]
# Build BIN with: blood build s0.main --release -o BIN
bin=$1 depth=${2:-1000000} kb=${3:-512}
ulimit -c 0
ulimit -s "$kb" || exit 1
one() {
  timeout 30 "$bin" "$1" "$depth" >/dev/null 2>&1
  echo "$1: exit $?"
}
for mode in parse open chain eval clone copy eq; do one "$mode" & done | sort
wait
