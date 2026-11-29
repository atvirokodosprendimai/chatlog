# Mistakes

Up: index.md

One entry per mistake, newest first: what broke and who felt it, the cause, the rule, where the rule lives.

## 2026-11-29 mrw ranges that ended on a closing brace dropped or doubled it (branch task/hermesingest)
- Who felt it: nobody outside; two builds failed (internal/store/kvfind.go lost the `}` of KVFind, internal/hermes/build.go
  had one twice) and a test run was spent on a refused plan.
- Cause: a delete or replace range written from memory of the line numbers, not from a read of the range's last line.
- Rule: read the range's last line before a range write, and run `go build ./...` after every multi-hunk plan; mrw's
  "closer line repeats" hint is a stop, not noise.
- Where it lives: note only (mrw prints the hint; nothing refuses the step).

## 2026-11-29 code written before its red test (branch task/hermesingest)
- Who felt it: nobody; the Hermes reader, the ingest pass and kv_fts were written first and their tests went green at the
  first run, so no test was seen red before its code.
- Cause: the shape was planned whole and written whole before the tests.
- Rule: red test first, per step; a test seen only green is checked by its mutant at the end (done: one per member).
- Where it lives: ~/fix/common-process.md (red test first); note only here.

## 2026-11-29 a compiled .pyc was committed with the Hermes plugin
- Who felt it: nobody yet; the branch task/hermes-memory carried packaging/hermes-plugin/chatlog/__pycache__/ in one commit.
- Cause: the live test imports the plugin, Python writes __pycache__ beside it, and `git add -A` took it.
- Rule: generated files are ignored, never staged by hand.
- Where it lives: .gitignore (`__pycache__/`).

## 2026-11-25 FTS search took seconds: the filter join read the row of every match
- Who felt it: every session's recall; /search mode=fts answered in 1.4-10 s on a 58k-exchange file, past a 2 s
  first-turn budget, so recall did not land.
- Cause: store.FTS joined fts to exchanges and filtered before ORDER BY bm25 ... LIMIT, so a common word (24k matches)
  read 24k rows, 5-20k preads per query; on a filesystem that caches no file data each one is a disk read.
- Rule: rank in the full-text index alone, then filter only the top candidates in rank order, batch by batch.
- Where it lives: internal/store/fts_test.go (TestFTSReadsTheRowsOfTheTopMatchesNotOfEveryMatch counts read
  syscalls; TestFTSRanksAsTheJoinDoesWhenTheFilterDropsMostMatches keeps the join's order).

## 2026-11-25 main went red on TestNoForbiddenWord
- Who felt it: CI on main (test ubuntu + macOS) for commit 4a9fef5; the maintainer saw the failed job.
- Cause: docs/open.md named local paths of the maintainer's other project; this repo is standalone and words_test.go refuses
  that word anywhere. Before the push only TestDocs was run, not the whole suite.
- Rule: before any push to main run `go test ./...` whole (it takes ~15 s), never a single test; local paths of other
  projects never go into this repo's docs.
- Where it lives: words_test.go (the gate that caught it); the run-whole-suite step is a note only.
