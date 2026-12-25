#!/bin/bash
# Makes sure that the compiler refuses wrong uses of the derives, with the right
# messages.
# Usage: refusals/run.sh
#
# A `test` block cannot hold code that the compiler refuses. So each file in this
# folder is the only file of a package in a temporary workspace. A comment
# "// refused: TEXT" gives the start of the message for the code after it. The
# compiler must give each of these messages, and no others.
cd "$(dirname "$0")/.." || exit 1
root=$PWD
work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT
# The compiler does not follow a link to a package, so this copies the packages.
# The tests are not necessary.
for package in cty hcl; do
  mkdir -p "$work/$package"
  find "$package" -maxdepth 1 -name '*.blood' ! -name '*_tests.blood' -exec cp {} "$work/$package/" \;
done
mkdir "$work/refused"
echo 'Workspace { members: ["cty", "hcl", "refused"], toolchain: "0.0.22" }' >"$work/workspace.blood"
echo 'Package { name: "refused", deps: [Dep { name: "cty" }, Dep { name: "hcl" }] }' >"$work/refused/package.blood"
cd "$work" || exit 1
failed=0 passed=0
for file in "$root"/refusals/*.blood; do
  cp "$file" refused/refused.blood
  blood check --all-errors 2>&1 </dev/null | sed -n 's/^\[[a-z]*\] rejected [a-z_]*: //p' | sort -u >found
  sed -n 's|^ *// refused: ||p' "$file" >wanted
  while IFS= read -r text; do
    if grep -qF -- "$text" found; then
      passed=$((passed + 1))
    else
      echo "MISSING in $(basename "$file"): $text"
      failed=$((failed + 1))
    fi
  done <wanted
  if others=$(grep -vFf wanted found); then
    echo "NOT EXPECTED in $(basename "$file"): $others"
    failed=$((failed + 1))
  fi
done
echo "refusals: $passed passed, $failed failed"
[ "$failed" -eq 0 ]
