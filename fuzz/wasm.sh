#!/bin/bash
# Makes sure that all libraries build for WebAssembly, and give the right results there.
# Usage: nix develop -c fuzz/wasm.sh
#
# This needs wasm-ld from LLVM, whose path is in BLOOD_WASM_LD, and wasmtime to run
# the program. The Nix shell has both.
cd "$(dirname "$0")/.." || exit 1
out=$(mktemp -d) || exit 1
trap 'rm -rf "$out"' EXIT
for mode in dev release; do
  if ! blood build fuzz.wasm.main "--$mode" --target wasm32-wasip1 -o "$out/fuzz.wasm" >"$out/log" 2>&1 </dev/null; then
    cat "$out/log"
    exit 1
  fi
  wasmtime "$out/fuzz.wasm" || exit 1
done
