# What is planned

Up: index.md

This file says, in general words, where the project is going. The maintainer keeps the project's own working log (branches,
hand-overs, measurements on a live store) privately; what lands is described in the leaf of each mechanism.

## Next
1. Roles instead of fixed shelves: the code asks a role (`system/<role>`, exactly one holder each) for the prefix it reads,
   so a user names their own shelves in memory. A fresh install works with plain general defaults.
2. Texts as notes: the messages the tool shows (instructions, wake, gate, hook and MCP texts) become notes with `{var}`
   placeholders filled from a value the command or hook has; a note can be locked for write.
3. A public seeder that writes the `system/*` notes from a file, so a user can bring their own vocabulary in one step
   without changing any other note.
4. No setup of one user in the code, tests or docs: examples and fixtures are made up; a user's own choices live in their
   memory.
5. A `version` verb, so an installed binary can be named.
6. An installer line for the opencode plugin (`chatlog install --opencode`) beside the Claude Code one.

## How to read the state
- What a mechanism does today: its leaf in `docs/` (headers in `index.md`), and the code.
- What went wrong and the rule it left: `mistakes.md` says the entry format; each rule lives in the check or test that
  refuses the step.
