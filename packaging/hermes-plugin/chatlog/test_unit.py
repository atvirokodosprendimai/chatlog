# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (C) 2026 Atviro kodo sprendimai
"""Offline checks of the chatlog Hermes provider: no Hermes, no chatlog server.

Hermes's provider base is stubbed and a fake chatlog server answers on a unix socket in a temp dir; each check reads
what the provider sent it. Run: python3 -B -I packaging/hermes-plugin/chatlog/test_unit.py
"""

import importlib.util
import json
import os
import socketserver
import sys
import tempfile
import threading
import types
from http.server import BaseHTTPRequestHandler
from pathlib import Path

HERE = Path(__file__).resolve().parent

# Hermes's own module, as far as the provider uses it
mp = types.ModuleType("agent.memory_provider")
mp.MemoryProvider = object
mp.RecallStatus = lambda **kw: types.SimpleNamespace(**kw)
mp.spawn_context_thread = lambda fn, name="": threading.Thread(target=fn, name=name)
sys.modules["agent"] = types.ModuleType("agent")
sys.modules["agent.memory_provider"] = mp

spec = importlib.util.spec_from_file_location("chatlog_provider_unit", HERE / "__init__.py")
mod = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mod)


class Fake:
    """A chatlog server: info is the /info answer (None: 404, as a server from before it); calls lists every request."""

    def __init__(self, info):
        self.info, self.calls = info, []


def serve(fake, path):
    class H(BaseHTTPRequestHandler):
        def log_message(self, *a):
            pass

        def answer(self, code, obj):
            body = json.dumps(obj).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            fake.calls.append(("GET", self.path, None))
            if self.path == "/info" and fake.info is not None:
                return self.answer(200, fake.info)
            self.answer(404, {"error": "not found"})

        def do_POST(self):
            n = int(self.headers.get("Content-Length") or 0)
            req = json.loads(self.rfile.read(n) or b"{}")
            fake.calls.append(("POST", self.path, req))
            if self.path == "/search":
                return self.answer(200, {"hits": [{"id": 7, "time": "2026-11-29", "project": "p", "words": "w", "answer_head": "a"}]})
            if self.path == "/kv/search":
                return self.answer(200, [{"key": "fact/quokka", "value": "the gate"}])
            self.answer(200, {"written": 1})

    class S(socketserver.ThreadingMixIn, socketserver.UnixStreamServer):
        daemon_threads = True

        def get_request(self):
            conn, _ = super().get_request()
            return conn, ("local", 0)

    srv = S(path, H)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv


FAILS = []


def check(name, cond, detail=""):
    print(("  ok   " if cond else "  FAIL ") + name + ("" if cond else " " + str(detail)))
    if not cond:
        FAILS.append(name)


def provider(tmp, fake, home_name="agent", turn_notes=None, env=None):
    home = os.path.join(tmp, home_name)
    os.makedirs(home, exist_ok=True)
    if turn_notes is not None:
        Path(home, "chatlog.json").write_text(json.dumps({"turn_notes": turn_notes}))
    sock = os.path.join(tmp, home_name + ".sock")
    srv = serve(fake, sock)
    os.environ["CHATLOG_SOCKET"] = sock
    os.environ.pop("CHATLOG_TURN_NOTES", None)
    os.environ.update(env or {})
    p = mod.ChatlogMemoryProvider()
    p.initialize("sid-1", hermes_home=home, agent_context="primary")
    return p, home, srv


def turn_notes_written(fake):
    return [c for c in fake.calls if c[1] == "/kv/write" and any(k.startswith("session/") for k in (c[2] or {}).get("set", {}))]


def turn(p):
    p.sync_turn("a question long enough to be a note", "an answer long enough to be kept", "sid-1")
    p.shutdown()


def main():
    os.environ.pop("CHATLOG_PROJECT", None)
    with tempfile.TemporaryDirectory(prefix="clu") as tmp:
        reads = lambda h: {"kv_search_modes": ["semantic", "fts"], "hermes": [os.path.join(tmp, h, "state.db")]}

        # the server reads this profile's state.db: no turn note, notes found by words on the first turn
        fake = Fake(reads("a"))
        p, home, srv = provider(tmp, fake, "a")
        turn(p)
        check("auto: no turn note when the server reads this profile", turn_notes_written(fake) == [], fake.calls)
        p._stopping = False
        block = p.prefetch("where is the quokka gate", "sid-1")
        fts = [c for c in fake.calls if c[1] == "/kv/search" and c[2].get("mode") == "fts"]
        check("first turn: notes by words (mode fts)", len(fts) == 1 and "fact/quokka" in block, block)
        srv.shutdown()

        # a server from before /info (404): a note per turn as before, never a kv search on the sync path, /info asked once
        fake = Fake(None)
        p, home, srv = provider(tmp, fake, "b")
        turn(p)
        check("auto + old server: a turn note", len(turn_notes_written(fake)) == 1, fake.calls)
        p._stopping = False
        p._search_block("anything", fast=True)
        check("old server: no kv search on the sync path", not [c for c in fake.calls if c[1] == "/kv/search"], fake.calls)
        check("old server: its 404 is kept, /info asked once", len([c for c in fake.calls if c[1] == "/info"]) == 1, fake.calls)
        srv.shutdown()

        # a new server that reads another profile: this one still writes its notes
        fake = Fake({"kv_search_modes": ["semantic", "fts"], "hermes": ["/elsewhere/state.db"]})
        p, home, srv = provider(tmp, fake, "c")
        turn(p)
        check("auto + server reading another profile: a turn note", len(turn_notes_written(fake)) == 1, fake.calls)
        srv.shutdown()

        # the flag: on keeps the old behaviour whatever the server reads; off writes none; the env wins over chatlog.json
        fake = Fake(reads("d"))
        p, home, srv = provider(tmp, fake, "d", turn_notes="on")
        turn(p)
        check("turn_notes on: a turn note though the server reads state.db", len(turn_notes_written(fake)) == 1, fake.calls)
        srv.shutdown()
        fake = Fake({"kv_search_modes": ["semantic"], "hermes": []})
        p, home, srv = provider(tmp, fake, "e", turn_notes="on", env={"CHATLOG_TURN_NOTES": "off"})
        turn(p)
        check("CHATLOG_TURN_NOTES off wins over chatlog.json on", turn_notes_written(fake) == [], fake.calls)
        srv.shutdown()
        fake = Fake(reads("e2"))
        p, home, srv = provider(tmp, fake, "e2", turn_notes="off", env={"CHATLOG_TURN_NOTES": "ON"})
        turn(p)
        check("CHATLOG_TURN_NOTES ON (any case) wins over chatlog.json off", len(turn_notes_written(fake)) == 1, fake.calls)
        srv.shutdown()

        # the server restarted without this profile: once the cached answer is old, the notes come back
        fake = Fake(reads("g"))
        p, home, srv = provider(tmp, fake, "g")
        turn(p)
        p._stopping = False
        fake.info = {"kv_search_modes": ["semantic", "fts"], "hermes": []}
        p._info_ttl = 0  # the answer is old at once: the test does not wait out 60 s
        turn(p)
        check("a server that stopped reading this profile gets the notes again", len(turn_notes_written(fake)) == 1, fake.calls)
        srv.shutdown()

        # a chatlog.json that is not an object is the defaults, as before
        fake = Fake(None)
        home = os.path.join(tmp, "h")
        os.makedirs(home)
        Path(home, "chatlog.json").write_text("null")
        q = mod.ChatlogMemoryProvider()
        try:
            q.initialize("sid-1", hermes_home=home, agent_context="primary")
            check("chatlog.json null: initialize stands, project h-fleet", q._project == "h-fleet" and q._turn_notes == "auto", q._project)
        except Exception as exc:
            check("chatlog.json null: initialize stands", False, exc)

        # deliberate memory writes stay, whatever turn_notes says
        fake = Fake(reads("f"))
        p, home, srv = provider(tmp, fake, "f")
        p.on_memory_write("add", "memory", "a durable fact", {})
        p.shutdown()
        check("MEMORY mirror still written", any(c[1] == "/kv/write" and any(k.startswith("memory/") for k in c[2]["set"]) for c in fake.calls), fake.calls)
        srv.shutdown()


if __name__ == "__main__":
    main()
