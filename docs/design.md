# Design of the HCL and cty port

This document records the decisions for the port of HCL and cty to Blood, and the reason for each one. cty is the type system that HCL uses.

## Goal

The goal is a complete public library with the features of `swift-hcl`.

Go defines the behavior. The reference versions are HCL v2.26.0 (commit `94e232b58b12531a80299e3aa7566f345e17c21b`) and `go-cty` v1.19.0. `swift-hcl` is the guide to structure. The port keeps the fixes that `swift-hcl` makes to Go bugs, and its rule that an invalid operation gives an error and not a panic. It does not keep differences that exist only because of Swift.

## Packages

The repository is a workspace. The compiler is pinned to 0.0.22.

| Package       | Contents                                             | Dependencies beyond `std` |
| ------------- | ---------------------------------------------------- | ------------------------- |
| `cty`         | Types, values, conversions, functions, and JSON      | None                      |
| `cty.stdlib`  | The cty standard library functions                   | `cty`, `regex`            |
| `cty.msgpack` | MessagePack encoding                                 | `cty`, `msgpack`          |
| `hcl`         | Native syntax, JSON syntax, diagnostics, decoding    | `cty`                     |
| `hcl.file`    | Reads a file and selects the parser by extension     | `hcl`                     |
| `hcl.write`   | Generates, edits, and formats native syntax          | `cty`, `hcl`              |
| `hcl.ext`     | Type expressions, dynamic blocks, `try`, `userfunc`  | `cty`, `hcl`              |
| `hclfmt`      | The formatting command                               | `hcl.write`               |

Only `hcl.file` and `hclfmt` use the file system. The other packages declare `caps: []` and take bytes. No package uses foreign code. Tests can use `verify`.

## Decisions

### Functions

Blood cannot store a function in a value. The caller implements a `Functions` trait, and the evaluator is generic over it. A wrapper type adds functions to another set. The standard library is one implementation.

### Values

A value owns its contents, and `.clone()` copies all of them. Evaluation borrows a value while it follows a chain such as `a.b.c`, and copies only the final result. An evaluation context borrows its parent.

### Numbers

A number is a binary float with 512 bits of precision, or an infinity. The float uses `std.bigint`. The `rational` package is exact, so it gives different results from Go. For example, a simulation of the Go rounding gives false for `1.1 * 1.1 == 1.21`, and `rational` gives true. The `rational` package also has no infinity.

### Capsules and marks

A capsule holds a type name and a `u64`. The number is an index into a table that the caller owns. A mark is a string.

### Decoding

There are two ways to decode: `@derive(hcl.Decode)` for structs, and specifications that a program builds at run time. Both use one decoder.

### Diagnostics

Parsing and evaluation return a value together with diagnostics (errors and warnings about the configuration). A `.get()` call fails with the diagnostics if there is an error. Errors and source ranges match Go. The text of a message does not have to match.

### Nesting depth

A depth limit gives a normal diagnostic before the stack overflows. The default is 256, and the caller can change it. Go has no such limit.

The limit applies to the depth of the syntax tree, not only to brackets. A long chain such as `1 + 1 + 1` makes a deep tree on its left side, so evaluation must loop over that side.

The parser uses one function for all binary operators. A function for each precedence level uses about eight times as much stack.

### Text

`cty` contains generated tables for NFC (the standard composed form of Unicode text). `hcl` uses the identifier tables of Go HCL. Invalid UTF-8 in a string becomes `U+FFFD`, because a Blood `str` holds valid UTF-8. Go keeps the raw bytes.

### Editing

An `hcl.write` file owns all of its nodes. The caller holds small ID handles and edits through the file. A handle of a removed node gives an error.

### License

The license is MPL-2.0, as in `swift-hcl`. A `NOTICE` file carries the notices of HCL, cty, and Go. Both files arrive with the first derived code.

## Proof of parity

1. The HCL specsuite.
2. Tests ported from Swift and Go.
3. Result files that a small Go program generates. The files are in the repository, so only a new generation needs Go.
4. Property tests of the parsers.

Tests run locally for now. GitHub Actions comes later. The README lists each difference from Go when the code for it arrives.

## Stages

0. A prototype of the function trait and value ownership.
1. The `cty` core with JSON.
2. `hcl` native syntax, evaluation, and diagnostics.
3. Typed decoding, `hcl.file`, and HCL JSON syntax.
4. `cty.stdlib`.
5. `hcl.write` and `hclfmt`.
6. `hcl.ext` and `cty.msgpack`.

Each stage has its own branch.

## Results of stage 0

The code is in `prototype/stage0`. It is not part of the library, and stage 2 replaces it.

- A caller wrapped a function set and added a function to it.
- A function with a body written as an HCL expression used the same trait. It called another such function and a wrapped function.
- A child context borrowed its parent.
- A read of one field did not allocate memory, for a variable that holds a list of 100,000 strings. A separate run read the whole variable. That run exceeded the allocation limit, which shows that the check works.

The table shows the deepest nesting that worked on an Apple silicon Mac. The search is accurate to about 5 percent and stopped at 262,144.

| Operation                               | 512 KiB stack | 8 MiB stack |
| --------------------------------------- | ------------- | ----------- |
| Parse, one function for each precedence | 53            | 905         |
| Parse, one function for all operators   | 441           | 7,433       |
| Evaluate                                | 265           | 4,489       |
| Copy or release a value                 | 262,144       | 262,144     |

The prototype functions are smaller than the final ones, so the final limits are lower. Blood gives its worker threads 8 MiB. A caller that parses on a thread with a smaller stack must set a lower limit. Stage 2 measures the limits again.
