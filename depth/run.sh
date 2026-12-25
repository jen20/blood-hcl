#!/bin/bash
# Makes sure that no operation needs more stack for deeper input.
# Usage: depth/run.sh [NAME...]
#
# Builds each program in this folder, or only the named ones, and runs all of
# its checks with a small stack. A new area is a new file: see depth.blood.
# The variables DEPTH, STACK_KB and SECONDS_MAX change the limits.
depth=${DEPTH:-1000000} kb=${STACK_KB:-512} limit=${SECONDS_MAX:-180}
cd "$(dirname "$0")/.." || exit 1
if [ $# -eq 0 ]; then
  for file in depth/*.blood; do
    name=$(basename "$file" .blood)
    case $name in depth | package) ;; *) set -- "$@" "$name" ;; esac
  done
fi
out=$(mktemp -d) || exit 1
trap 'rm -rf "$out"' EXIT
ulimit -c 0
passed=0 failed=0
for name in "$@"; do
  # The compiler removes some recursion only in a release build.
  for mode in dev release; do
    bin=$out/$name-$mode
    # Clang warns about the target in the Nix shell, so show errors only.
    if ! blood build "depth.$name.main" "--$mode" -o "$bin" >"$out/log" 2>&1 </dev/null; then
      cat "$out/log"
      exit 1
    fi
    checks=$("$bin") && [ -n "$checks" ] || exit 1
    for check in $checks; do
      (ulimit -s "$kb" && exec timeout "$limit" "$bin" "$check" "$depth") >/dev/null 2>&1
      code=$?
      if [ $code -eq 0 ]; then
        passed=$((passed + 1))
      else
        failed=$((failed + 1))
        # 1 is a wrong result, 124 is too slow, and 139 is a stack overflow.
        echo "FAILED $name $mode $check: exit $code"
      fi
    done
  done
done
echo "depth $depth, stack $kb KiB: $passed passed, $failed failed"
[ "$failed" -eq 0 ]
