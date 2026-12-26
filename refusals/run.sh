#!/bin/bash
# Makes sure that the compiler refuses wrong uses of the derives, and a use of the
# file system without permission, with the right messages.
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
# The tests are not necessary, but `hcl` names the package `programs` for them.
for package in cty hcl programs; do
  mkdir -p "$work/$package"
  find "$package" -maxdepth 1 -name '*.blood' ! -name '*_tests.blood' -exec cp {} "$work/$package/" \;
done
mkdir "$work/refused"
echo 'Workspace { members: ["cty", "hcl", "programs", "refused"], toolchain: "0.0.22" }' >"$work/workspace.blood"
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

# Only a package that permits it can use the package that reads files.
mkdir hcl/file
find "$root/hcl/file" -maxdepth 1 -name '*.blood' ! -name '*_tests.blood' -exec cp {} hcl/file/ \;
echo 'Workspace { members: ["cty", "hcl", "hcl/file", "programs", "refused"], toolchain: "0.0.22" }' >workspace.blood
cat >refused/refused.blood <<'END'
namespace refused

@derive(hcl.Decode)
pub struct Config { a: i64 }

pub fn load() -> Config needs { std.sys.Fs } fails { hcl.Diagnostics } { hcl.file.decode_file<Config>("a.hcl", hcl.EvalContext.new()).get()? }
END
# Checks the package with this dependency. The output must have the text.
check_dependency() {
  echo "Package { name: \"refused\", deps: [Dep { name: \"hcl\" }, $1] }" >refused/package.blood
  if blood check 2>&1 </dev/null | tee found | grep -qF -- "$2"; then
    passed=$((passed + 1))
  else
    echo "MISSING for the dependency $1: $2"
    cat found
    failed=$((failed + 1))
  fi
}
check_dependency 'Dep { name: "hcl.file" }' "dependency 'hcl.file' requires capability .Fs, not granted"
check_dependency 'Dep { name: "hcl.file", caps: [.Fs] }' "ok: check"

echo "refusals: $passed passed, $failed failed"
[ "$failed" -eq 0 ]
