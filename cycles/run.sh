#!/bin/bash
# Makes sure that no function calls itself, except those in known.txt.
# Usage: cycles/run.sh
#
# This looks at the code that the compiler makes for the programs in depth, for
# hclfmt and for fuzz, before the optimizer removes a call. So a new operation is
# in the review only after a program in depth uses it.
# JOBS changes how many programs the compiler builds at the same time.
cd "$(dirname "$0")/.." || exit 1
out=$(mktemp -d) || exit 1
trap 'rm -rf "$out"' EXIT
names="hclfmt fuzz"
for file in depth/*.blood; do
  name=$(basename "$file" .blood)
  case $name in depth | package) ;; *) names="$names depth.$name" ;; esac
done
blood build cycles.main --release -o "$out/cycles" >"$out/log" 2>&1 || { cat "$out/log"; exit 1; }
build() { blood build "$1.main" --dev --emit ir -o "$out/ir/$1" >"$out/$1.log" 2>&1 </dev/null || { cat "$out/$1.log"; exit 1; }; }
export -f build
export out
mkdir "$out/ir"
# The command in quotes is for the shells that xargs starts.
# shellcheck disable=SC2016
echo "$names" | tr ' ' '\n' | xargs -P "${JOBS:-6}" -n 1 bash -c 'build "$1"' build || exit 1
"$out/cycles" cycles/known.txt "$out"/ir/*/*.ll
