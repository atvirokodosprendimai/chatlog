# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (C) 2026 Atviro kodo sprendimai
"""Live checks for the chatlog Hermes memory provider (issue #3 acceptance).

Runs against the real chatlog server on this machine; skips when it is down.
No fabricated results: every assertion reads what the server actually returned.
Its notes go to a project of its own (CHATLOG_PROJECT, default hermes-provider-test)
and are deleted at the end, so a profile's own notes are never touched.

    python3 packaging/hermes-plugin/chatlog/test_provider.py
    HERMES_AGENT_SRC=/path/to/hermes-agent python3 packaging/hermes-plugin/chatlog/test_provider.py

The Hermes agent package must be importable: installed, or its source tree named by HERMES_AGENT_SRC.
"""

import hashlib
import importlib.util
import os
import sys
import time
import uuid
from pathlib import Path

HERE = Path(__file__).resolve().parent
AGENT_SRC = os.environ.get("HERMES_AGENT_SRC", "")
if AGENT_SRC:
    sys.path.insert(0, AGENT_SRC)
os.environ.setdefault("CHATLOG_PROJECT", "hermes-provider-test")
PROJECT = os.environ["CHATLOG_PROJECT"]
# The checks below read the per-turn notes: the flag keeps them on, whatever the server ingests (test_unit.py checks auto).
os.environ.setdefault("CHATLOG_TURN_NOTES", "on")

spec = importlib.util.spec_from_file_location("chatlog_provider_under_test", HERE / "__init__.py")
assert spec is not None and spec.loader is not None
mod = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mod)

PASS, FAIL, SKIP = 0, 0, 0


def check(name, cond, detail=""):
    global PASS, FAIL
    if cond:
        PASS += 1
        print(f"  ok   {name}")
    else:
        FAIL += 1
        print(f"  FAIL {name} {detail}")


def notes(p, prefix, full=False):
    return mod._request(p._socket, "POST", "/kv/read", {"project": PROJECT, "prefixes": [prefix], "full": full}, 5.0) or []


def own(p, prefix, marker, full=True):
    return [n for n in notes(p, prefix, full) if marker in (n.get("value", "") + n.get("body", ""))]


def main():
    global SKIP
    p = mod.ChatlogMemoryProvider()
    if not p.is_available():
        print(f"SKIP: chatlog server not available ({p.unavailable_reason()})")
        SKIP += 1
        return

    home = os.environ.get("HERMES_HOME", os.path.expanduser("~/.hermes"))
    sid = "provider-test-" + uuid.uuid4().hex[:8]
    marker = "provider-test-marker-" + uuid.uuid4().hex[:8]
    p.initialize(sid, hermes_home=home, agent_context="primary")
    check("initialize binds socket", p._socket is not None)
    check("project from CHATLOG_PROJECT", p._project == PROJECT, p._project)
    check("backup_paths has data dir", p.backup_paths() == [p._data_dir])
    blk = p.system_prompt_block()
    check("system prompt: past not now, search first, kv_write", all(
        s in blk for s in ("not the state now", "chat_get(id=N)", "search chatlog first", "kv_write")), blk)

    # Recall: real hits, ids present, excerpt marked; a word every archive has.
    block = p.prefetch("chatlog search", sid)
    check("prefetch returns recall", len(block) > 0, repr(block[:120]))
    check("hits carry ids", "id=" in block, repr(block[:200]))
    check("truncation marked", "excerpt" in block)
    check("then-not-now rule present", "not the state now" in block)
    check("recall_status counts", p.recall_status().count > 0)
    check("cache hit identical", p.prefetch("chatlog search", sid) == block)

    # Writes: a turn lands; shutdown waits for it, so no sleep is needed before the read.
    token = "ghp_" + "a1B2c3D4e5" * 4
    long_text = "ééééééééé " * 1200  # ~12 KB of two-byte letters: over the byte limits, under them in characters
    p.sync_turn(marker + " question about the fleet " + token, marker + " answer " + long_text, sid)
    p.sync_turn(marker + " second question, a resumed session must not overwrite it", marker + " second answer", sid)
    p.shutdown()
    p._stopping = False
    found = own(p, "session/", marker)
    check("sync_turn notes stored before shutdown returned", len(found) == 2, f"{len(found)} found")
    if found:
        check("turn note has body", all(n.get("body") for n in found))
        check("head within 200 bytes", all(len(n["value"].encode()) <= 200 for n in found))
        check("body within 8192 bytes", all(len(n["body"].encode()) <= 8192 for n in found))
        check("secret redacted before storing", not any(token in n["value"] + n["body"] for n in found))

    # A resumed session is a new process: its counter starts at 1 again; it must not overwrite.
    r = mod.ChatlogMemoryProvider()
    r.initialize(sid, hermes_home=home, agent_context="primary")
    time.sleep(1.1)  # a new second: the stamp differs as it would on any real resume
    r.sync_turn(marker + " turn after resume, counter back at one", marker + " answer after resume", sid)
    r.shutdown()
    check("resume keeps earlier turns", len(own(p, "session/", marker)) == 3)

    # Built-in memory mirror: add then remove.
    mem = marker + " durable fact"
    key = mod._MEMORY_KEY_PREFIX + "memory/" + hashlib.sha256(mem.encode()).hexdigest()[:12]
    p.on_memory_write("add", "memory", mem, {})
    p.shutdown(); p._stopping = False
    got = mod._request(p._socket, "POST", "/kv/read", {"project": PROJECT, "keys": [key]}, 5.0) or []
    check("on_memory_write mirrored", any(marker in n.get("value", "") for n in got))
    p.on_memory_write("remove", "memory", mem, {})
    p.shutdown(); p._stopping = False
    got = mod._request(p._socket, "POST", "/kv/read", {"project": PROJECT, "keys": [key]}, 5.0) or []
    check("remove mirrored (note gone)", not any(n.get("value") for n in got))

    # Non-primary contexts (the values Hermes passes): recall yes, writes no.
    for ctx in ("subagent", "cron", "flush"):
        sec = mod.ChatlogMemoryProvider()
        sec.initialize(sid + "-" + ctx, hermes_home=home, agent_context=ctx)
        check(f"{ctx}: recall works", "id=" in sec.prefetch("chatlog search", sid + "-" + ctx))
        sec.sync_turn(marker + f" {ctx} write attempt", "should not land " + marker, sid + "-" + ctx)
        sec.on_memory_write("add", "memory", marker + f" {ctx} memory attempt", {})
        sec.shutdown()
    check("non-primary writes blocked", len(own(p, "session/", marker)) == 3 and not own(p, "memory/", marker))

    # Failure mode: dead socket -> marked note naming the cause, never silent empty.
    dead = mod.ChatlogMemoryProvider()
    dead._data_dir = "/nonexistent-chatlog-dir"
    dead._socket = None
    out = dead.prefetch("anything", "s")
    check("failure is marked, not empty", "unavailable" in out and "chatlog server" in out, repr(out))
    dead.sync_turn("a" * 50, "b" * 50, "s")
    t = time.monotonic()
    dead.shutdown()
    check("a failed write does not hang shutdown", time.monotonic() - t < 2.0)

    # Clean up everything this run wrote.
    left = [n["key"] for n in own(p, "session/", marker, full=True)] + [n["key"] for n in own(p, "memory/", marker)]
    if left:
        mod._request(p._socket, "POST", "/kv/write", {"project": PROJECT, "del": left}, 5.0)
    check("cleanup", not own(p, "session/", marker) and not own(p, "memory/", marker))

    print(f"\n{PASS} passed, {FAIL} failed, {SKIP} skipped")
    sys.exit(1 if FAIL else 0)


if __name__ == "__main__":
    main()