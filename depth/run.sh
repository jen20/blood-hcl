#!/bin/bash
# Makes sure that no operation needs more stack for deeper input.
# Usage: depth/run.sh [NAME...]
#
# Builds each program in this folder, or only the named ones, and runs all of
# its checks with a small stack. A new area is a new file: see depth.blood.
# The variables DEPTH, STACK_KB and SECONDS_MAX change the limits, and JOBS
# changes how many checks run at the same time. One check can use 12 GB of
# memory, so the default is low. SECONDS_MAX counts processor time, so a check
# does not fail because the computer is busy.
depth=${DEPTH:-1000000} kb=${STACK_KB:-512} limit=${SECONDS_MAX:-180} jobs=${JOBS:-4}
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
    for check in $checks; do echo "$name $mode $check"; done >>"$out/checks"
  done
done

# Runs one check, and writes a line with its result.
run_check() {
  # The real time has a limit too, for a check that waits without end.
  # The braces hide what Bash says about a check that a signal ends.
  { (ulimit -s "$kb" && ulimit -t "$limit" && exec timeout $((limit * 10)) "$out/$1-$2" "$3" "$depth"); } >/dev/null 2>&1
  code=$?
  # 1 is a wrong result, 124, 137 or 152 is too slow, and 139 is a stack
  # overflow.
  if [ $code -eq 0 ]; then echo passed; else echo "FAILED $1 $2 $3: exit $code"; fi
}
export -f run_check
export depth kb limit out
# The command in quotes is for the shells that xargs starts.
# shellcheck disable=SC2016
xargs -P "$jobs" -n 3 bash -c 'run_check "$@"' run_check <"$out/checks" >"$out/results"
passed=$(grep -c '^passed$' "$out/results")
failed=$(($(wc -l <"$out/checks") - passed))
grep -v '^passed$' "$out/results" | sort
echo "depth $depth, stack $kb KiB: $passed passed, $failed failed"
[ "$failed" -eq 0 ]
