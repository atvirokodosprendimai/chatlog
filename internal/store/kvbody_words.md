# kvWrite and a key's body: words before code

Intent. A `set` names a key's head. Before this change it also replaced the whole note, so a key that had a body and was
set without one lost the body from every read (the history kept it; the write warned). Three agents lost a body that way
on 2026-12-11. Now a set changes only what it names: the head always, the body only when the write has a body entry
for that key.

Promise (what a caller may believe when the write returns success):
- `set {k: h}` with no `body` entry for k: k's head is h and its body is the body k had before this write (its last
  row in the same scope, if that row is live); no warning about the body.
- `set {k: h}, body {k: "text"}`: the body is "text" (as before).
- `set {k: h}, body {k: ""}`: the body is gone from reads; the history keeps it; when k had a body the write warns
  "k: body dropped (N bytes) ...". An empty body on a key with no body writes nothing more and warns nothing.
- A key whose last row is deleted, or that never existed, starts with no body (a delete ends the note).
- Every set path gets this: MCP kv_write and the CLI (both through api.go -> Store.KVWriteOut), kvq push/claim/done,
  hook counters, wake: they all reach kvWrite, the one place the rule lives.

Deferred on purpose: no new way to keep an old head while changing only the body (a body still needs its key in set);
expires is not carried over (a set without expires still clears it, as before); kvq keeps passing its body explicitly.

The code in plain English (kvWrite):
1. A body entry still needs its key in set. Its text: "" is now allowed and means drop; any other text is checked as
   before (at most KVBodyMax bytes, UTF-8, no NUL).
2. Inside the write transaction, for each set key in sorted order, read its last row in its scope: value, deleted, body
   (NULL read as "").
3. The body to write: the body entry when the write has one for the key (also ""); otherwise the old body when the last
   row is live (deleted = 0); otherwise "".
4. When the write has an entry "" and the last row is live with a body of length > 0, warn that the body was dropped.
5. Changed is computed as before from value and deleted, and the row is inserted with the body chosen in step 3.
