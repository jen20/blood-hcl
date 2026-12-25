This is a Blood workspace (`workspace.blood`; each member has a `package.blood`).
Read `docs/design.md` before you change the design.
Run `blood guide` for syntax/laws, `blood guide std` for typed stdlib signatures, and `blood guide list` for all topics.
Run `blood check` and `blood test` after edits (both auto-sync disk).
No input can overflow the stack. Code that follows the nesting of its input must not recurse: keep pending work in a `Vec`.
