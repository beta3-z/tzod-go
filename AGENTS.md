# Agent instructions: tzod-go

Applies to every coding agent. Read `PLAN.md` before you change code.

## Code style
- MUST NOT write comments in code. Names and structure say what the code does; the reason for a change goes in the
  commit message. Decisions and formats that names cannot show go in `PLAN.md`.
- The only exception is a comment that a tool reads: `//go:` directives and `#!` lines.
