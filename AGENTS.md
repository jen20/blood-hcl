This is a Blood workspace (`workspace.blood`; each member has a `package.blood`).
Read `docs/design.md` before you change the design.
Run `blood guide` for syntax/laws, `blood guide std` for typed stdlib signatures, and `blood guide list` for all topics.
Run `blood check` and `blood test` after edits (both auto-sync disk).
No input can overflow the stack. Code that follows the nesting of its input must not recurse: keep pending work in a `Vec`.
Run `depth/run.sh` after you change code that handles nested input. It needs the Nix shell, and it runs operations at 1,000,000 levels with a 512 KiB stack. A new area is a new file in `depth/`, as `depth/depth.blood` explains.
