# kvWrite and a key's body: words before code

Intent. A `set` names a key's head. Before this change it also replaced the whole note, so a key that had a body and was
set without one lost the body from every read (the history kept it; the write warned). Agents lost a body that way.
Now a set changes only what it names: the head always, the body only when the write has a body entry
for that key.

Promise (what a caller may believe when the write returns success):
- `set {k: h}` with no `body` entry for k: k's head is h and its body is the body k had before this write (its last
  row in the same scope, if that row is live); no warning about the body.
- `set {k: h}, body {k: "text"}`: the body is "text" (as before).
- `set {k: h}, body {k: ""}`: the body is gone from reads; the history keeps it; when k had a body the write warns
  "k: body dropped (N bytes) ...". An empty body on a key with no body writes nothing more and warns nothing.
- A key whose last row is deleted, or that never existed, starts with no body (a delete ends the note).
- An inc or dec keeps the counted key's body too: it is the other write that rewrites a key without naming its body.
- A set that names one note twice (from the global scope "g" and "global/g") is refused, like a key both set and
  deleted: which head and which body it should keep has no answer.
- Every set path gets this: MCP kv_write and the CLI (both through api.go -> Store.KVWriteOut), kvq push/claim/done,
  hook counters, wake: they all reach kvWrite; kvWrite and kvIncTx read the carried body through one helper, liveBody.

Deferred on purpose: no new way to keep an old head while changing only the body (a body still needs its key in set);
expires is not carried over (a set without expires still clears it, as before); kvq keeps passing its body explicitly.
A head-only set keeps a body that may no longer fit the new head: that is a choice (keep the old body unless the writer says otherwise), and
body "" is how a writer says the body is done.

The code in plain English:
1. A body entry still needs its key in set. Its text: "" is now allowed and means drop; any other text is checked as
   before (at most KVBodyMax bytes, UTF-8, no NUL).
2. Set keys are walked in sorted order; a key landing on the same (scope, stored key) as an earlier one refuses the write.
3. Inside the write transaction, for each set key: Changed is computed from its last row's value and deleted, as before.
4. With no body entry, or an entry "": liveBody reads the last row's body in that scope ("" when the row is a delete or
   there is none). No entry: that body is written. Entry "" and the old body is not empty: warn "body dropped (N bytes)".
5. The row is inserted with the chosen body. kvIncTx inserts its new number with liveBody's body.
