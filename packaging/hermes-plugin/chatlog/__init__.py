# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (C) 2026 Atviro kodo sprendimai
"""chatlog memory provider for Hermes Agent (issue #3).

chatlog is this agent's memory: every turn, the top matching excerpts of past
conversations are injected into context without a tool call, and every turn is
kept in chatlog: the chatlog server reads Hermes's own session store (state.db)
when `chatlog install --hermes` opted it in, else this provider writes each turn
as a note (the old way, kept for a server that does not read Hermes). A hit is
what was said then, not the state now; every hit carries its id and is marked as
an excerpt, so a truncated chunk can never pass as complete evidence.

Local only: the provider speaks HTTP over chatlog's unix socket, the same server
and store Claude Code's hooks and the chatlog MCP server use. No network, no
cloud, no credentials, no second store. The chatlog MCP server (chat_search,
kv_*, ...) stays mounted for deliberate queries and notes; this provider adds
the automatic recall path, it does not duplicate those tools.

Install: packaging/hermes-plugin/install.sh, or copy this directory to
$HERMES_HOME/plugins/chatlog/ and set ``memory.provider: chatlog`` in config.yaml.
One instance per profile load; all state is per-instance (multiplex contract).
"""

from __future__ import annotations

import glob
import hashlib
import http.client
import json
import logging
import os
import shutil
import socket
import tempfile
import threading
import time
from pathlib import Path
from typing import Any, Callable, Dict, List, Optional

from agent.memory_provider import MemoryProvider, RecallStatus, spawn_context_thread

try:  # Hermes's own secret scrubber; a turn may carry a pasted token
    from agent.redact import redact_sensitive_text as _hermes_redact
except Exception:  # pragma: no cover - older Hermes
    _hermes_redact = None

logger = logging.getLogger(__name__)

_SEARCH_TIMEOUT = 2.0     # sync prefetch budget: local FTS, normally under a second
_RERANK_TIMEOUT = 10.0    # background path: embed + rerank via the configured endpoints
_AVAIL_TIMEOUT = 0.25     # is_available connect probe: local IPC, not network
_FTS_KV_TIMEOUT = 0.5     # sync first-turn notes lookup: the server's full-text index of kv, milliseconds
_INFO_TIMEOUT = 0.5       # GET /info: what the server can do (kv fts, which Hermes files it reads)
_INFO_TTL = 60.0          # how long an /info answer (or its failure) stands: a server restarted with other files is seen
_WRITE_TIMEOUT = 5.0
_TOP_HITS = 5
_TOP_KV = 3
_WORDS_CLIP = 300
_ANSWER_CLIP = 200
_BLOCK_MAX = 2600         # chars of recall injected per turn
# The server counts bytes, not characters (internal/store/kv.go): a value over KVHard (500) or a body over
# KVBodyMax (8192) refuses the whole write, a value over KVSoft (200) is kept with a warning.
_KV_VALUE_BYTES = 200
_KV_BODY_BYTES = 8192
# The plugin's own key prefixes (its per-turn and memory notes), not chatlog roles: the server never reads them by name.
_TURN_KEY_PREFIX = "session/"
_MEMORY_KEY_PREFIX = "memory/"
# Per-turn notes: "auto" writes them only while the server does not read this profile's state.db itself;
# "on" always (the behaviour before the server read Hermes), "off" never. Env CHATLOG_TURN_NOTES, then chatlog.json.
_TURN_NOTES_MODES = ("auto", "on", "off")


def _clip(text: str, n: int) -> str:
    text = " ".join((text or "").split())
    return text if len(text) <= n else text[: n - 1] + "…"


def _clip_bytes(text: str, n: int) -> str:
    """At most n UTF-8 bytes, never a split character; "…" (3 bytes) marks a cut."""
    raw = (text or "").encode()
    if len(raw) <= n:
        return text or ""
    return raw[: n - 3].decode(errors="ignore") + "…"


def _redact(text: str) -> str:
    """Secrets out before a turn is stored; force: a store is a boundary that keeps text for good."""
    if not text or _hermes_redact is None:
        return text or ""
    try:
        return _hermes_redact(text, force=True)
    except Exception:
        logger.warning("chatlog: redaction failed; the turn is not stored")
        raise


def _default_data_dir() -> str:
    """Mirror config.DataDir(): $CHATLOG_DIR, else ${XDG_DATA_HOME:-~/.local/share}/chatlog."""
    base = os.environ.get("XDG_DATA_HOME") or os.path.join(os.path.expanduser("~"), ".local", "share")
    return os.environ.get("CHATLOG_DIR") or os.path.join(base, "chatlog")


def _socket_candidates(data_dir: str) -> List[str]:
    """Mirror config.Socket(): sha256(abs data dir)[:8 hex], under $XDG_RUNTIME_DIR
    or the per-user temp dir. The server may have been started with a different
    TMPDIR than this process (Hermes sets its own), so also probe the macOS
    per-user temp roots and /tmp."""
    h = hashlib.sha256(os.path.abspath(data_dir).encode()).hexdigest()[:8]
    uid = os.getuid()
    out: List[str] = []
    env_sock = os.environ.get("CHATLOG_SOCKET")
    if env_sock:
        out.append(env_sock)
    xdg = os.environ.get("XDG_RUNTIME_DIR")
    if xdg:
        out.append(os.path.join(xdg, f"chatlog-{h}.sock"))
    out.append(os.path.join(tempfile.gettempdir(), f"chatlog-{uid}", f"{h}.sock"))
    out.extend(sorted(glob.glob(f"/var/folders/*/*/T/chatlog-{uid}/{h}.sock")))
    out.append(os.path.join("/tmp", f"chatlog-{uid}", f"{h}.sock"))
    seen = set()
    return [p for p in out if not (p in seen or seen.add(p))]


def _find_socket(data_dir: str) -> Optional[str]:
    for path in _socket_candidates(data_dir):
        if os.path.exists(path):
            return path
    return None


class _UnixHTTP(http.client.HTTPConnection):
    """HTTP over a unix socket; Host header 'chatlog' as the CLI uses."""

    def __init__(self, sock_path: str, timeout: float):
        super().__init__("chatlog", timeout=timeout)
        self._sock_path = sock_path

    def connect(self) -> None:
        s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        s.settimeout(self.timeout)
        s.connect(self._sock_path)
        self.sock = s


def _request(sock_path: str, method: str, path: str, body: Optional[dict], timeout: float) -> Any:
    conn = _UnixHTTP(sock_path, timeout)
    try:
        payload = json.dumps(body).encode() if body is not None else None
        headers = {"Content-Type": "application/json"} if payload else {}
        conn.request(method, path, body=payload, headers=headers)
        resp = conn.getresponse()
        data = resp.read()
        if resp.status != 200:
            raise RuntimeError(f"chatlog {path}: HTTP {resp.status}: {data[:200]!r}")
        return json.loads(data) if data else None
    finally:
        conn.close()


def _why(exc: Exception) -> str:
    """The cause of a failed round, in words the operator can act on."""
    if isinstance(exc, (FileNotFoundError, ConnectionRefusedError)) or str(exc) == "no socket":
        return "the chatlog server does not answer on its socket; start `chatlog server`"
    if isinstance(exc, (socket.timeout, TimeoutError)):
        return f"the search took longer than {_SEARCH_TIMEOUT:g} s"
    return _clip(f"{type(exc).__name__}: {exc}", 160)


class ChatlogMemoryProvider(MemoryProvider):
    """Local transcript archive as structural memory. One instance per load."""

    def __init__(self) -> None:
        self._data_dir = _default_data_dir()
        self._socket: Optional[str] = None
        self._project = ""
        self._session_id = ""
        self._agent_context = ""
        self._hermes_home = ""
        self._lock = threading.Lock()
        self._cache: Dict[str, str] = {}          # session_id -> formatted recall block
        self._cache_query: Dict[str, str] = {}
        self._inflight: set = set()
        self._pending_writes = 0
        self._turn_no: Dict[str, int] = {}
        self._last_count = 0
        self._last_chars = 0
        self._avail_cache: Optional[bool] = None
        self._avail_at = 0.0
        self._stopping = False
        self._turn_notes = "auto"
        self._info: Optional[dict] = None         # the server's GET /info; None: unknown (not answering)
        self._info_at = float("-inf")             # monotonic time of that answer, under _lock
        self._info_ttl = _INFO_TTL

    # -- identity / availability -------------------------------------------

    @property
    def name(self) -> str:
        return "chatlog"

    def is_available(self) -> bool:
        """Binary + data dir + a socket that answers. Local IPC only, no network."""
        now = time.monotonic()
        if self._avail_cache is not None and now - self._avail_at < 2.0:
            return self._avail_cache
        ok = False
        try:
            binary = shutil.which("chatlog") or os.path.join(os.path.expanduser("~"), ".local", "bin", "chatlog")
            if os.path.isfile(binary) and os.path.isdir(self._data_dir):
                sock = self._socket or _find_socket(self._data_dir)
                if sock:
                    conn = _UnixHTTP(sock, _AVAIL_TIMEOUT)
                    try:
                        conn.connect()
                        ok = True
                    finally:
                        conn.close()
        except Exception:
            ok = False
        self._avail_cache, self._avail_at = ok, now
        return ok

    def unavailable_reason(self) -> str:
        if not os.path.isdir(self._data_dir):
            return f"chatlog data dir {self._data_dir} does not exist — run `chatlog install`"
        if not _find_socket(self._data_dir):
            return "chatlog server socket not found — start `chatlog server`"
        return "chatlog server does not answer on its socket — start `chatlog server`"

    def backup_paths(self) -> List[str]:
        d = self._data_dir
        return [d] if os.path.isdir(d) else []

    # -- lifecycle ----------------------------------------------------------

    def initialize(self, session_id: str, **kwargs) -> None:
        self._session_id = session_id or ""
        self._hermes_home = str(kwargs.get("hermes_home") or "")
        self._agent_context = str(kwargs.get("agent_context") or "")
        self._data_dir = _default_data_dir()
        self._socket = _find_socket(self._data_dir)
        # Project for this profile's notes: env > $HERMES_HOME/chatlog.json > the profile's name (internal/hermes/find.go,
        # profileProject, keeps the same rule; it adds the agent_suffix role, none by default: set "project" here to match).
        project = os.environ.get("CHATLOG_PROJECT", "")
        cfg: Dict[str, Any] = {}
        if self._hermes_home:
            try:
                cfg = json.loads((Path(self._hermes_home) / "chatlog.json").read_text())
            except Exception:
                cfg = {}
        if not isinstance(cfg, dict):  # null, a list: not a config, the defaults
            cfg = {}
        if not project:
            project = str(cfg.get("project") or "")
        if not project:
            profile = os.path.basename(self._hermes_home.rstrip("/")) if self._hermes_home else ""
            project = profile if profile and profile != ".hermes" else "hermes"
        self._project = project
        mode = str(os.environ.get("CHATLOG_TURN_NOTES") or cfg.get("turn_notes") or "auto").lower()
        if mode not in _TURN_NOTES_MODES:
            logger.warning("chatlog: turn_notes %r is not one of %s; auto is used", mode, ", ".join(_TURN_NOTES_MODES))
            mode = "auto"
        self._turn_notes = mode
        with self._lock:
            self._info, self._info_at = None, float("-inf")
        self._stopping = False
        logger.info("chatlog provider: project=%s socket=%s turn_notes=%s", self._project, self._socket, self._turn_notes)

    def _load_info(self) -> Optional[dict]:
        """GET /info, its answer kept _INFO_TTL seconds. A server from before it (404) is one without fts or Hermes
        ingest; one not answering is unknown (None), and unknown keeps the turn notes and skips the fts lookup."""
        now = time.monotonic()
        with self._lock:
            if now - self._info_at < self._info_ttl:
                return self._info
        if not self._socket:
            self._socket = _find_socket(self._data_dir)
        info: Optional[dict] = None
        if self._socket:
            try:
                got = _request(self._socket, "GET", "/info", None, _INFO_TIMEOUT)
                info = got if isinstance(got, dict) else {}
            except RuntimeError as exc:
                if "HTTP 404" in str(exc):
                    info = {"kv_search_modes": ["semantic"], "hermes": []}
            except Exception as exc:
                logger.debug("chatlog /info: %s", exc)
        with self._lock:
            self._info, self._info_at = info, now
        return info

    def _kv_fts(self) -> bool:
        info = self._load_info() or {}
        return "fts" in (info.get("kv_search_modes") or [])

    def _server_reads_this_profile(self) -> bool:
        """Whether the server ingests this profile's state.db itself: then a turn note would only repeat it."""
        info = self._load_info()
        if not info or not self._hermes_home:
            return False
        mine = os.path.realpath(os.path.join(self._hermes_home, "state.db"))
        return any(os.path.realpath(str(p)) == mine for p in (info.get("hermes") or []))

    def _writes_turn_notes(self) -> bool:
        if self._turn_notes == "on":
            return True
        if self._turn_notes == "off":
            return False
        return not self._server_reads_this_profile()

    def _writes_allowed(self) -> bool:
        # Multiplex: only the primary agent writes; subagent, cron and flush contexts recall read-only.
        return self._agent_context in ("", "primary")

    def system_prompt_block(self) -> str:
        return (
            "## chatlog: your memory\n"
            "chatlog, a local archive of past conversations and notes, is this session's memory: "
            "relevant excerpts are injected with each turn, no tool call needed, and every turn is kept in it.\n"
            "- A hit is what was said then, not the state now. Verify against code and config before acting on it.\n"
            "- Hits are excerpts, never complete evidence; each carries an id. Read the whole exchange with "
            "chat_get(id=N) when it matters.\n"
            "- When you lack context, or a question comes with no context, search chatlog first "
            "(chat_search with the user's own words, kv_search for notes) before guessing or answering.\n"
            f"- To remember something for later, write it with kv_write (project \"{self._project}\"): "
            "one line under 200 bytes, a pointer to where the detail lies. chatlog is the only memory store."
        )

    # -- recall -------------------------------------------------------------

    def _kv_notes(self, req: dict, timeout: float) -> List[dict]:
        """The profile's notes for a recall; a failure is logged and costs only the notes, never the recall."""
        try:
            return _request(self._socket, "POST", "/kv/search", req, timeout) or []
        except Exception as exc:
            logger.debug("chatlog kv_search (%s): %s", req.get("mode") or "semantic", exc)
            return []

    def _search_block(self, query: str, fast: bool = False) -> str:
        """One search round; formats the recall block. Raises on failure.

        fast=True is the sync first-turn path: local FTS only (2 s cap, normally well under one),
        notes included when the server has their full-text index (kv mode fts).
        The background path (fast=False) runs the full embed+rerank pipeline
        and adds the profile's notes by meaning; it may take seconds, off the turn path.
        """
        if not self._socket:
            self._socket = _find_socket(self._data_dir)
        if not self._socket:
            raise RuntimeError("no socket")
        timeout = _SEARCH_TIMEOUT if fast else _RERANK_TIMEOUT
        resp = _request(
            self._socket, "POST", "/search",
            {"query": query, "limit": _TOP_HITS, "role": "any", "origin": "all",
             "mode": "fts" if fast else "rerank"},
            timeout,
        )
        hits = resp.get("hits") or []
        degraded = resp.get("degraded") or []
        kv_hits: List[dict] = []
        kv_req = {"query": query, "project": self._project, "limit": _TOP_KV}
        if not fast:
            kv_hits = self._kv_notes(kv_req, timeout)
        if self._kv_fts() and not kv_hits:  # first turn, or the embedder down or empty: the notes by their words
            kv_hits = self._kv_notes(dict(kv_req, mode="fts"), _FTS_KV_TIMEOUT)
        lines: List[str] = []
        for i, h in enumerate(hits, 1):
            when = str(h.get("time", ""))[:10]
            proj = h.get("project") or "?"
            words = _clip(h.get("words", ""), _WORDS_CLIP)
            answer = _clip(h.get("answer_head", ""), _ANSWER_CLIP)
            line = f"{i}. (id={h.get('id')}, {when}, {proj}) \"{words}\""
            if answer:
                line += f" → {answer}"
            line += f" [excerpt; full: chat_get(id={h.get('id')})]"
            lines.append(line)
        for k in kv_hits[:_TOP_KV]:
            key = k.get("key", "?")
            val = _clip(k.get("value", ""), 160)
            lines.append(f"- note {key}: {val} [kv; full: kv_read]")
        if not lines:
            self._last_count, self._last_chars = 0, 0
            return ""
        header = "[chatlog recall — excerpts of past conversations; what was said then, not the state now]"
        block = header + "\n" + "\n".join(lines)
        if degraded:
            block += "\n[retrieval degraded: " + "; ".join(str(d) for d in degraded) + "]"
        if len(block) > _BLOCK_MAX:
            block = block[: _BLOCK_MAX - 1] + "… [recall truncated]"
        self._last_count = len(hits) + len(kv_hits[:_TOP_KV])
        self._last_chars = len(block)
        return block

    def prefetch(self, query: str, session_id: str = "", **kwargs) -> str:
        sid = session_id or self._session_id
        query = (query or "").strip()
        if not query:
            return ""
        with self._lock:
            if self._cache_query.get(sid) == query and sid in self._cache:
                return self._cache[sid]
        # Cache miss: one bounded synchronous FTS round, so a new session gets recall with no tool call.
        # The full embed+rerank recall for this query is queued for the next turn.
        try:
            block = self._search_block(query, fast=True)
        except Exception as exc:
            logger.warning("chatlog prefetch failed: %s", exc)
            self._last_count, self._last_chars = 0, 0
            return f"[chatlog recall unavailable this turn: {_why(exc)}; chat_search may still answer]"
        with self._lock:
            self._cache[sid] = block
            self._cache_query[sid] = query
        self.queue_prefetch(query, sid)
        return block

    def queue_prefetch(self, query: str, session_id: str = "", **kwargs) -> None:
        sid = session_id or self._session_id
        query = (query or "").strip()
        if not query or self._stopping:
            return
        with self._lock:
            if sid in self._inflight:
                return
            self._inflight.add(sid)

        def work() -> None:
            try:
                block = self._search_block(query)
                with self._lock:
                    self._cache[sid] = block
                    self._cache_query[sid] = query
            except Exception as exc:
                logger.debug("chatlog queue_prefetch failed: %s", exc)
            finally:
                with self._lock:
                    self._inflight.discard(sid)

        spawn_context_thread(work, name="chatlog-prefetch").start()

    def recall_status(self) -> RecallStatus:
        return RecallStatus(provider_label="chatlog", count=self._last_count)

    # -- writes -------------------------------------------------------------

    def _kv_write(self, set_map: Dict[str, str], body: Optional[Dict[str, str]] = None,
                  delete: Optional[List[str]] = None) -> None:
        if not self._socket:
            self._socket = _find_socket(self._data_dir)
        if not self._socket:
            raise RuntimeError("no socket")
        req: Dict[str, Any] = {"project": self._project, "set": set_map}
        if body:
            req["body"] = body
        if delete:
            req["del"] = delete
        _request(self._socket, "POST", "/kv/write", req, _WRITE_TIMEOUT)

    def _spawn_write(self, what: str, fn: Callable[[], None]) -> None:
        """A write off the turn path; shutdown() waits for it, so a one-shot run does not exit before it lands."""
        with self._lock:
            self._pending_writes += 1

        def work() -> None:
            try:
                fn()
            except Exception as exc:
                logger.warning("chatlog %s write failed: %s", what, exc)
            finally:
                with self._lock:
                    self._pending_writes -= 1

        spawn_context_thread(work, name=f"chatlog-{what}").start()

    def sync_turn(self, user_content: str, assistant_content: str, session_id: str = "", **kwargs) -> None:
        if not self._writes_allowed() or self._stopping:
            return
        user_content, assistant_content = user_content or "", assistant_content or ""
        if len(user_content) + len(assistant_content) < 40:
            return  # nothing worth a note
        sid = session_id or self._session_id
        with self._lock:
            n = self._turn_no.get(sid, 0) + 1
            self._turn_no[sid] = n
        # The stamp keeps a resumed session (a new process, its counter back at 1) from overwriting earlier turns.
        key = f"{_TURN_KEY_PREFIX}{sid[:16]}/{time.strftime('%Y%m%dT%H%M%SZ', time.gmtime())}-{n:04d}"

        def write() -> None:
            # decided off the turn path: GET /info may wait for its timeout
            if not self._writes_turn_notes():
                return  # the server reads this turn from Hermes's own state.db: a note would repeat it
            user, assistant = _redact(user_content), _redact(assistant_content)
            head = _clip_bytes(_clip(user, 90) + " → " + _clip(assistant, 90), _KV_VALUE_BYTES)
            body = _clip_bytes("user: " + user + "\nassistant: " + assistant, _KV_BODY_BYTES)
            self._kv_write({key: head}, {key: body})

        self._spawn_write("turn", write)

    def on_memory_write(self, action: str, target: str, content: str, metadata: Optional[dict] = None) -> None:
        """Mirror built-in MEMORY.md / USER.md writes into chatlog notes (when the built-in store is on)."""
        if not self._writes_allowed() or self._stopping or target not in ("memory", "user"):
            return
        metadata = metadata or {}

        def key_of(text: str) -> str:
            return _MEMORY_KEY_PREFIX + target + "/" + hashlib.sha256((text or "").encode()).hexdigest()[:12]

        def note(text: str) -> tuple:
            clean = _redact(text)
            return ({key_of(text): _clip_bytes(_clip(clean, _KV_VALUE_BYTES), _KV_VALUE_BYTES)},
                    {key_of(text): _clip_bytes(clean, _KV_BODY_BYTES)})

        def write() -> None:
            if action == "add":
                self._kv_write(*note(content))
            elif action == "replace":
                old = str(metadata.get("previous_content") or "")
                self._kv_write(*note(content), delete=[key_of(old)] if old else None)
            elif action == "remove":
                old = str(metadata.get("previous_content") or content)
                self._kv_write({}, delete=[key_of(old)])

        self._spawn_write("memory", write)

    # -- session boundaries ---------------------------------------------------

    def on_session_switch(self, new_session_id: str, parent_session_id: str = "",
                          reset: bool = False, **kwargs) -> None:
        with self._lock:
            if reset:
                self._cache.clear()
                self._cache_query.clear()
                self._turn_no.clear()
            self._session_id = new_session_id or ""

    def on_session_end(self, messages: List[dict]) -> None:
        pass  # turns are kept already (the server reads state.db, or sync_turn wrote them); nothing to flush

    def shutdown(self) -> None:
        """Wait for the pending writes (each bounded by its timeout); a background recall is not waited for."""
        self._stopping = True
        deadline = time.monotonic() + _WRITE_TIMEOUT + 1.0
        while time.monotonic() < deadline:
            with self._lock:
                if self._pending_writes == 0:
                    return
            time.sleep(0.05)
        logger.warning("chatlog: %d write(s) still pending at shutdown", self._pending_writes)

    # -- config / tools -------------------------------------------------------

    def get_config_schema(self) -> List[Dict[str, Any]]:
        return [
            {"key": "project", "description": "chatlog project for this profile's notes (default: the profile's name, hermes for ~/.hermes)", "default": ""},
            {"key": "turn_notes", "description": "a chatlog note per turn: auto (only while the chatlog server does not read this profile's state.db), on, off", "default": "auto"},
        ]

    def save_config(self, values: Dict[str, Any], hermes_home: str) -> None:
        path = Path(hermes_home) / "chatlog.json"
        cfg: Dict[str, Any] = {}
        try:
            cfg = json.loads(path.read_text())
        except Exception:
            pass
        cfg.update({k: v for k, v in values.items() if v not in (None, "")})
        path.write_text(json.dumps(cfg, indent=2) + "\n")

    def get_tool_schemas(self) -> List[Dict[str, Any]]:
        # The chatlog MCP server already exposes chat_search/chat_get/kv_*;
        # duplicating them here would shadow the mounted tools. Recall is the job.
        return []


def register(ctx) -> None:
    ctx.register_memory_provider(ChatlogMemoryProvider())