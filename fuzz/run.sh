#!/bin/bash
# Gives many changed copies of real files to every parser and decoder.
# Usage: fuzz/run.sh [TARGET...]
#
# Without arguments, it runs all targets. CASES is the number of cases for each
# target, and FIRST the number of the first one: other numbers are other texts.
# The cases of a target run in parts, JOBS of them at the same time, with a stack
# of STACK_KB. MODE is dev or release. For a trap, this finds the number of the
# case. `show TARGET NUMBER` as arguments of the program writes the text of a case.
cases=${CASES:-100000} first=${FIRST:-0} kb=${STACK_KB:-512} jobs=${JOBS:-4} mode=${MODE:-release}
part=${PART:-10000}
cd "$(dirname "$0")/.." || exit 1
out=$(mktemp -d) || exit 1
trap 'rm -rf "$out"' EXIT
ulimit -c 0
# Clang warns about the target in the Nix shell, so show errors only.
if ! blood build fuzz.main "--$mode" -o "$out/fuzz" >"$out/log" 2>&1 </dev/null; then
  cat "$out/log"
  exit 1
fi
[ $# -gt 0 ] || for name in $("$out/fuzz"); do set -- "$@" "$name"; done
[ $# -gt 0 ] || exit 1

run_part() {
  file=$out/$1-$2
  # The braces hide what Bash says about a program that a signal ends.
  { (ulimit -s "$kb" && exec timeout 1800 "$out/fuzz" "$1" "$2" "$part"); } >"$file" 2>&1
  code=$?
  # 1 means that there are lines about problems.
  if [ $code -gt 1 ]; then
    { (ulimit -s "$kb" && exec timeout 1800 "$out/fuzz" "$1" "$2" "$part" trace); } >"$file.trace" 2>&1
    echo "FAILED $(grep "^$1 " "$file.trace" | tail -1): exit $code, $(tail -1 "$file.trace")" >>"$file"
  fi
}
export -f run_part
export kb out part
for target in "$@"; do
  for ((i = 0; i < cases; i += part)); do echo "$target $((first + i))"; done
done >"$out/parts"
# The command in quotes is for the shells that xargs starts.
# shellcheck disable=SC2016
xargs -P "$jobs" -n 2 bash -c 'run_part "$@"' run_part <"$out/parts"
cat "$out"/*-*[0-9] | grep '^FAILED' | sort
failed=$(cat "$out"/*-*[0-9] | grep -c '^FAILED')
echo "$# targets, at least $cases cases each, stack $kb KiB, $mode: $failed failed"
[ "$failed" -eq 0 ]
