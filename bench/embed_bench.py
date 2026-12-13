#!/usr/bin/env python3
"""embed_bench: measure a local embedder process (chatlog-embed) against TEI.

Pipe: gen (pure) -> DIR/texts-<size>.ndjson + DIR/rerank.json -> run (one per backend x batch)
-> results NDJSON -> table (pure) -> markdown on stdout.

Standard library only, Python 3.9+, so a stock macOS python3 runs it.
Subcommands: gen, run, table, selftest (embed_bench.py SUBCOMMAND --help).
"""
import argparse
import base64
import json
import math
import os
import platform
import queue
import random
import resource
import statistics
import struct
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request

SIZES = (64, 512, 2048, 4000)
N_TEXTS = 100
TOKEN_LIMIT = 4000  # chatlog's chunk limit, as TEI counts tokens (with <s> and </s>)
# Bytes per XLM-R token on this made-up text: TEI /tokenize measured 2.45-2.49 per size on the generated
# fixtures (2026-12-13). Used when no TEI is given; with --tei gen calibrates per size instead.
BYTES_PER_TOKEN = 2.5
FILL = {64: 1.0, 512: 1.0, 2048: 1.0, 4000: 0.95}  # the largest size aims a little under the limit
RERANK_DOCS = 20
RERANK_DOC_TOKENS = 200
MIN_COSINE = 0.999

# --- pure: no file, no network, no process, no clock (selftest covers this block) ---


def percentile(vals, p):
    """The p-th percentile, linear between the closest ranks (numpy's default)."""
    s = sorted(vals)
    if not s:
        return float("nan")
    k = (len(s) - 1) * p / 100.0
    lo = int(math.floor(k))
    hi = min(lo + 1, len(s) - 1)
    return s[lo] + (s[hi] - s[lo]) * (k - lo)


def cosine(a, b):
    dot = sum(x * y for x, y in zip(a, b))
    na = math.sqrt(sum(x * x for x in a))
    nb = math.sqrt(sum(y * y for y in b))
    if na == 0.0 or nb == 0.0:
        return 0.0
    return dot / (na * nb)


def f32_b64(vec):
    """A vector as base64 of little-endian f32 (the form chatlog stores a vector in)."""
    return base64.b64encode(struct.pack("<%df" % len(vec), *vec)).decode("ascii")


def b64_f32(s):
    raw = base64.b64decode(s)
    return list(struct.unpack("<%df" % (len(raw) // 4), raw))


def kendall_tau(a, b):
    """Kendall tau-a of two score lists over the same items: 1 same order, -1 reversed."""
    n = len(a)
    conc = disc = 0
    for i in range(n):
        for j in range(i + 1, n):
            s = (a[i] - a[j]) * (b[i] - b[j])
            if s > 0:
                conc += 1
            elif s < 0:
                disc += 1
    pairs = n * (n - 1) / 2.0
    return (conc - disc) / pairs if pairs else 1.0


def rank_order(scores):
    """Item indexes from the highest score down (ties by index)."""
    return sorted(range(len(scores)), key=lambda i: (-scores[i], i))


def positions_differ(a, b):
    return sum(1 for x, y in zip(rank_order(a), rank_order(b)) if x != y)


def batch_cuts(n, batch):
    """Request sizes for n texts in requests of batch: 100, 32 -> 32, 32, 32, 4."""
    out = []
    while n > 0:
        k = min(batch, n)
        out.append(k)
        n -= k
    return out


def summarize(req_ms, req_items):
    """Per-item ms of each request (its ms / its texts), items/s over the summed request time, p50 and p95."""
    per = [ms / k for ms, k in zip(req_ms, req_items)]
    total_s = sum(req_ms) / 1000.0
    return {
        "per_item_ms": per,
        "items_per_s": sum(req_items) / total_s if total_s > 0 else 0.0,
        "p50": percentile(per, 50),
        "p95": percentile(per, 95),
        "total_s": total_s,
    }


def est_tokens(text):
    return int(math.ceil(len(text.encode("utf-8")) / BYTES_PER_TOKEN))


def target_bytes(size, bytes_per_token):
    return int(round(size * FILL.get(size, 1.0) * bytes_per_token))


# Made-up words from a syllable table: Latin letters plus Lithuanian letters. Never real text.
ONSETS = ("", "", "b", "d", "g", "k", "l", "m", "n", "p", "r", "s", "t", "v", "j",
          "č", "š", "ž", "dž", "st", "kr", "pr", "tr", "gl", "sk")
VOWELS = ("a", "e", "i", "o", "u", "y", "a", "e", "i", "ą", "ę", "ė", "į", "ų", "ū", "ai", "ie", "uo", "au")
CODAS = ("", "", "", "", "s", "n", "r", "l", "k", "t", "š", "m")
ENDS = (".", ".", ".", "?", "!")


def _word(rng):
    n = rng.choice((1, 2, 2, 2, 3, 3, 4))
    return "".join(rng.choice(ONSETS) + rng.choice(VOWELS) + rng.choice(CODAS) for _ in range(n))


def _sentence(rng, topic, share):
    words = [_word(rng) for _ in range(rng.randint(4, 14))]
    if topic and rng.random() < share:
        for w in rng.sample(topic, rng.randint(1, len(topic))):
            words.insert(rng.randrange(len(words) + 1), w)
    if rng.random() < 0.25:
        words.insert(rng.randrange(len(words) + 1), str(rng.randint(0, 9999)))
    if rng.random() < 0.3:
        i = rng.randrange(len(words) - 1)
        words[i] += rng.choice((",", ",", ";", ":"))
    s = " ".join(words)
    return s[:1].upper() + s[1:] + rng.choice(ENDS)


def _code_line(rng):
    name = _word(rng) + "_" + _word(rng)
    args = ", ".join(rng.choice((str(rng.randint(0, 512)), '"%s"' % _word(rng), _word(rng)))
                     for _ in range(rng.randint(1, 3)))
    form = rng.choice(("%(n)s = %(f)s(%(a)s)", "if %(n)s > %(i)d { return %(f)s(%(a)s); }",
                       "%(n)s.%(f)s(%(a)s)  # %(c)s", "let %(n)s = %(f)s[%(i)d]?;"))
    return form % {"n": name, "f": _word(rng), "a": args, "i": rng.randint(1, 99), "c": _word(rng)}


def cut_bytes(text, nbytes):
    """The longest prefix of text, cut at a space, whose UTF-8 form is at most nbytes."""
    b = text.encode("utf-8")
    if len(b) <= nbytes:
        return text
    head = b[:nbytes].decode("utf-8", "ignore")
    i = head.rfind(" ")
    return (head[:i] if i > 0 else head).rstrip()


def _text(rng, nbytes, topic=None, share=0.0):
    parts = []
    size = 0
    while size < nbytes + 64:
        if rng.random() < 0.08:
            piece = "\n" + _code_line(rng) + "\n"
        else:
            piece = _sentence(rng, topic, share) + ("\n\n" if rng.random() < 0.1 else " ")
        parts.append(piece)
        size += len(piece.encode("utf-8"))
    return cut_bytes("".join(parts), nbytes).strip()


def gen_texts(seed, size, n, bytes_per_token):
    """n made-up texts of about size tokens; the same seed gives the same texts."""
    rng = random.Random("texts-%s-%d" % (seed, size))
    nbytes = target_bytes(size, bytes_per_token)
    return [_text(rng, nbytes) for _ in range(n)]


def gen_rerank(seed, bytes_per_token):
    """One made-up query and 20 made-up docs of mixed relevance (how often a sentence carries the query's words)."""
    rng = random.Random("rerank-%s" % seed)
    topic = [_word(rng) for _ in range(4)]
    query = " ".join(topic[:2] + [_word(rng)] + topic[2:]) + "?"
    levels = [3] * 3 + [2] * 4 + [1] * 5 + [0] * (RERANK_DOCS - 12)
    rng.shuffle(levels)
    share = {3: 0.9, 2: 0.5, 1: 0.15, 0: 0.0}
    nbytes = int(round(RERANK_DOC_TOKENS * bytes_per_token))
    docs = [_text(rng, nbytes, topic, share[lv]) for lv in levels]
    return {"query": query, "docs": docs, "relevance": levels}


def _fmt(x, form="%.1f"):
    return "-" if x is None else form % x


def _same(ref, run):
    return ref is not None and (run is ref or run.get("path") == ref.get("path"))


def _parity(ref, run, size):
    if ref is None:
        return "-"
    if _same(ref, run):
        return "ref"
    a, b = ref["embed"].get(size), run["embed"].get(size)
    if not a or not b:
        return "-"
    if len(a["vecs"]) != len(b["vecs"]):
        return "count %d vs %d" % (len(b["vecs"]), len(a["vecs"]))
    cos = [cosine(b64_f32(x), b64_f32(y)) for x, y in zip(a["vecs"], b["vecs"])]
    s = "%.6f / %.6f" % (min(cos), sum(cos) / len(cos))
    return s + " LOW" if min(cos) < MIN_COSINE else s


def table_md(ref, runs):
    """One markdown table of embed rows and one of rerank rows; ref is the TEI result (or None)."""
    out = ["| backend | device | size | batch | items/s | p50 ms/item | p95 ms/item | cold start s (load_s) "
           "| binary MB | peak RSS MB | cosine vs TEI min / mean |",
           "|---|---|---|---|---|---|---|---|---|---|---|"]
    srcs = []
    for run in runs:
        r = run["run"]
        cold = "-" if r.get("cold_s") is None else (
            "%.2f (%s)" % (r["cold_s"], _fmt(r.get("load_s"), "%.2f")))
        mb = None if r.get("bin_bytes") is None else r["bin_bytes"] / 1048576.0
        if r.get("rss_src") and r["rss_src"] not in srcs:
            srcs.append(r["rss_src"])
        for size in sorted(run["embed"]):
            e = run["embed"][size]
            out.append("| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |" % (
                r["backend"], r["device"], size, r["batch"], _fmt(e["items_per_s"]), _fmt(e["p50"], "%.2f"),
                _fmt(e["p95"], "%.2f"), cold, _fmt(mb), _fmt(r.get("rss_mb")), _parity(ref, run, size)))
    out += ["", "| backend | device | batch | rerank order of %d docs vs TEI | max abs score diff | median ms |"
            % RERANK_DOCS, "|---|---|---|---|---|---|"]
    for run in runs:
        r, rr = run["run"], run.get("rerank")
        if not rr:
            continue
        if ref is None or not ref.get("rerank"):
            order, diff = "-", "-"
        elif _same(ref, run):
            order, diff = "ref", "-"
        else:
            a, b = ref["rerank"]["scores"], rr["scores"]
            d = positions_differ(a, b)
            order = "same order" if d == 0 else "tau %.3f, %d of %d positions differ" % (kendall_tau(a, b), d, len(a))
            diff = "%.4f" % max(abs(x - y) for x, y in zip(a, b))
        out.append("| %s | %s | %s | %s | %s | %s |" % (
            r["backend"], r["device"], r["batch"], order, diff, _fmt(rr.get("median_ms"))))
    if srcs:
        out += ["", "peak RSS: " + "; ".join(srcs)]
    return "\n".join(out) + "\n"


# --- end pure ---


def _case_percentile():
    assert percentile([5.0], 50) == 5.0
    assert percentile([1.0, 2.0, 3.0, 4.0], 50) == 2.5
    assert abs(percentile(list(range(1, 101)), 95) - 95.05) < 1e-9
    assert percentile([3.0, 1.0, 2.0], 0) == 1.0 and percentile([3.0, 1.0, 2.0], 100) == 3.0


def _case_cosine():
    assert abs(cosine([1.0, 0.0], [1.0, 0.0]) - 1.0) < 1e-12
    assert abs(cosine([1.0, 0.0], [0.0, 2.0])) < 1e-12
    assert abs(cosine([1.0, 1.0], [-1.0, -1.0]) + 1.0) < 1e-12
    assert abs(cosine([3.0, 4.0], [6.0, 8.0]) - 1.0) < 1e-12


def _case_f32_roundtrip():
    v = [0.0, 1.0, -2.5, 0.125, 1e-3, -3.4028234663852886e38]
    back = b64_f32(f32_b64(v))
    assert len(back) == len(v)
    assert back[:4] == [0.0, 1.0, -2.5, 0.125], back
    assert abs(back[4] - 1e-3) < 1e-9
    import base64
    assert base64.b64decode(f32_b64([1.0])) == b"\x00\x00\x80\x3f"  # little-endian f32


def _case_kendall():
    assert kendall_tau([1, 2, 3, 4], [10, 20, 30, 40]) == 1.0
    assert kendall_tau([1, 2, 3, 4], [4, 3, 2, 1]) == -1.0
    assert abs(kendall_tau([1, 2, 3, 4], [1, 3, 2, 4]) - 4.0 / 6.0) < 1e-12


def _case_order():
    assert rank_order([0.1, 0.9, 0.5]) == [1, 2, 0]
    assert positions_differ([0.1, 0.9, 0.5], [0.2, 0.8, 0.6]) == 0
    assert positions_differ([0.1, 0.9, 0.5], [0.6, 0.8, 0.2]) == 2


def _case_batch_cuts():
    assert batch_cuts(100, 32) == [32, 32, 32, 4]
    assert batch_cuts(100, 1) == [1] * 100
    assert batch_cuts(64, 32) == [32, 32]
    assert batch_cuts(3, 32) == [3]


def _case_summarize():
    s = summarize([100.0, 300.0], [1, 3])  # 100 ms per item both times
    assert s["per_item_ms"] == [100.0, 100.0], s
    assert abs(s["items_per_s"] - 10.0) < 1e-9, s  # 4 items in 0.4 s
    assert s["p50"] == 100.0 and s["p95"] == 100.0


def _case_gen_deterministic():
    a = gen_texts(1, 512, 5, 3.0)
    b = gen_texts(1, 512, 5, 3.0)
    c = gen_texts(2, 512, 5, 3.0)
    assert a == b and a != c
    assert len(set(a)) == 5, "texts of one size are not all different"
    r1, r2 = gen_rerank(1, 3.0), gen_rerank(1, 3.0)
    assert r1 == r2 and len(r1["docs"]) == 20 and len(r1["relevance"]) == 20


def _case_gen_sizes():
    for size in SIZES:
        texts = gen_texts(7, size, 20, BYTES_PER_TOKEN)
        toks = [est_tokens(t) for t in texts]
        mean = sum(toks) / len(toks)
        want = target_bytes(size, BYTES_PER_TOKEN) / BYTES_PER_TOKEN
        assert abs(mean - want) <= max(0.1 * want, 8), (size, mean, want)
        assert max(toks) <= 4000, (size, max(toks))
    for d in gen_rerank(7, BYTES_PER_TOKEN)["docs"]:
        assert 160 <= est_tokens(d) <= 210, est_tokens(d)


def _case_gen_alphabet():
    text = "".join(gen_texts(3, 2048, 10, 3.0))
    assert any(ch in text for ch in "ąčęėįšųūž"), "no Lithuanian letters"
    assert any(ch.isdigit() for ch in text), "no digits"
    assert "(" in text and "\n" in text, "no code-like lines"


def _case_table():
    import base64  # noqa: F401
    run = lambda backend, vecs, scores, path: {  # noqa: E731
        "path": path,
        "run": {"backend": backend, "device": "cpu", "batch": 1, "cold_s": 1.5, "load_s": 1.2,
                "bin_bytes": 2 * 1024 * 1024, "rss_mb": 300.0, "rss_src": "VmHWM"},
        "embed": {64: {"size": 64, "items_per_s": 50.0, "p50": 20.0, "p95": 25.0,
                       "vecs": [f32_b64(v) for v in vecs]}},
        "rerank": {"scores": scores, "median_ms": 12.0},
    }
    ref = run("tei", [[1.0, 0.0], [0.0, 1.0]], [0.9, 0.1, 0.5], "tei.ndjson")
    ref["run"].update(cold_s=None, load_s=None, bin_bytes=None, rss_mb=None)
    good = run("candle", [[1.0, 0.0], [0.0, 1.0]], [0.8, 0.2, 0.4], "c.ndjson")
    bad = run("ort", [[1.0, 0.1], [0.0, 1.0]], [0.1, 0.9, 0.5], "o.ndjson")
    md = table_md(ref, [ref, good, bad])
    lines = md.splitlines()
    rows = [ln for ln in lines if ln.startswith("| candle") or ln.startswith("| ort") or ln.startswith("| tei")]
    assert any("1.000000 / 1.000000" in r for r in rows if r.startswith("| candle")), md
    assert any("LOW" in r for r in rows if r.startswith("| ort")), md
    assert not any("LOW" in r for r in rows if r.startswith("| candle")), md
    assert "same order" in md and "positions differ" in md, md
    assert any(r.startswith("| tei") and "| - |" in r for r in rows), md


CASES = [
    ("percentile", _case_percentile),
    ("cosine", _case_cosine),
    ("f32 base64 round trip", _case_f32_roundtrip),
    ("kendall tau", _case_kendall),
    ("rank order and positions", _case_order),
    ("batch cuts", _case_batch_cuts),
    ("summarize", _case_summarize),
    ("gen deterministic", _case_gen_deterministic),
    ("gen sizes near targets", _case_gen_sizes),
    ("gen alphabet", _case_gen_alphabet),
    ("table", _case_table),
]


def cmd_selftest(_args=None):
    failed = 0
    for name, fn in CASES:
        try:
            fn()
            print("ok   %s" % name)
        except Exception as e:  # a case fails on any exception, a stub too
            failed += 1
            print("FAIL %s: %s: %s" % (name, type(e).__name__, e))
    print("selftest: %d ok, %d failed" % (len(CASES) - failed, failed))
    return 1 if failed else 0


def _read_lines(path):
    with open(path, encoding="utf-8") as f:
        return [json.loads(ln) for ln in f if ln.strip()]


def _write_lines(path, items):
    with open(path, "w", encoding="utf-8") as f:
        for it in items:
            f.write(json.dumps(it, ensure_ascii=False) + "\n")


def http_post(url, obj, timeout):
    req = urllib.request.Request(url, data=json.dumps(obj).encode("utf-8"),
                                 headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return json.loads(r.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        raise RuntimeError("%s: HTTP %d: %s" % (url, e.code, e.read()[:300].decode("utf-8", "replace")))


def tei_tokens(url, texts, timeout=120):
    """Token count of each text as TEI's /tokenize counts it (special tokens included), 10 texts a request."""
    out = []
    for i in range(0, len(texts), 10):
        out += [len(t) for t in http_post(url.rstrip("/") + "/tokenize", {"inputs": texts[i:i + 10]}, timeout)]
    return out


def cmd_gen(a):
    os.makedirs(a.out, exist_ok=True)
    report = {"seed": a.seed, "counted_by": "tei /tokenize" if a.tei else "bytes / %.1f" % BYTES_PER_TOKEN,
              "sizes": {}}
    rerank_bpt = BYTES_PER_TOKEN
    for size in SIZES:
        bpt = BYTES_PER_TOKEN
        if a.tei:  # calibrate: bytes per token measured on 5 samples, then generate to that
            sample = gen_texts(a.seed, size, 5, bpt)
            bpt = sum(len(t.encode("utf-8")) for t in sample) / float(sum(tei_tokens(a.tei, sample)))
        texts = gen_texts(a.seed, size, N_TEXTS, bpt)
        if a.tei:
            toks = tei_tokens(a.tei, texts)
            over = [i for i, k in enumerate(toks) if k > TOKEN_LIMIT]
            for i in over:  # cut to the limit by the measured ratio, then count again
                texts[i] = cut_bytes(texts[i], int(len(texts[i].encode("utf-8")) * (TOKEN_LIMIT - 16) / toks[i]))
            if over:
                for i, k in zip(over, tei_tokens(a.tei, [texts[i] for i in over])):
                    toks[i] = k
                if max(toks) > TOKEN_LIMIT:
                    raise RuntimeError("size %d: a text still has %d tokens > %d" % (size, max(toks), TOKEN_LIMIT))
        else:
            toks = [est_tokens(t) for t in texts]
        if size == 512:
            rerank_bpt = bpt
        _write_lines(os.path.join(a.out, "texts-%d.ndjson" % size), texts)
        nb = [len(t.encode("utf-8")) for t in texts]
        report["sizes"][str(size)] = {"bytes_per_token": round(bpt, 3), "tokens_min": min(toks),
                                      "tokens_mean": round(sum(toks) / float(len(toks)), 1),
                                      "tokens_max": max(toks), "bytes_mean": round(sum(nb) / float(len(nb)), 1)}
        print("gen size %4d: %d texts, tokens/text min %d mean %.0f max %d (%s), bytes/token %.2f" % (
            size, len(texts), min(toks), sum(toks) / float(len(toks)), max(toks), report["counted_by"], bpt))
    rr = gen_rerank(a.seed, rerank_bpt)
    toks = tei_tokens(a.tei, rr["docs"]) if a.tei else [est_tokens(d) for d in rr["docs"]]
    report["rerank"] = {"docs": len(rr["docs"]), "tokens_min": min(toks), "tokens_max": max(toks)}
    print("gen rerank: 1 query, %d docs, tokens/doc min %d max %d" % (len(rr["docs"]), min(toks), max(toks)))
    with open(os.path.join(a.out, "rerank.json"), "w", encoding="utf-8") as f:
        json.dump(rr, f, ensure_ascii=False, indent=1)
    with open(os.path.join(a.out, "gen.json"), "w", encoding="utf-8") as f:
        json.dump(report, f, indent=1)
    return 0


class Tei:
    """The reference: TEI over HTTP, the same requests as the process gets."""

    def __init__(self, embed_url, rerank_url, timeout):
        self.embed_url = embed_url.rstrip("/") + "/embed"
        self.rerank_url = rerank_url.rstrip("/") + "/rerank"
        self.timeout = timeout

    def embed(self, texts):
        return http_post(self.embed_url, {"inputs": texts, "truncate": True}, self.timeout)

    def rerank(self, query, docs):
        scores = [None] * len(docs)
        for r in http_post(self.rerank_url, {"query": query, "texts": docs, "truncate": True}, self.timeout):
            scores[r["index"]] = r["score"]
        return scores

    def close(self):
        return {}


class Proc:
    """chatlog-embed as a child: NDJSON lines on stdin, one answer line each on stdout, 'ready load_s=X' on stderr."""

    def __init__(self, argv, ready_timeout, req_timeout):
        self.req_timeout = req_timeout
        self.err_tail = []
        self.out = queue.Queue()
        self.ready = queue.Queue()
        t0 = time.perf_counter()
        self.p = subprocess.Popen(argv, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        threading.Thread(target=self._pump_out, daemon=True).start()
        threading.Thread(target=self._pump_err, daemon=True).start()
        try:
            line = self.ready.get(timeout=ready_timeout)
        except queue.Empty:
            self._kill()
            raise RuntimeError("no ready line within %d s; stderr: %s" % (ready_timeout, " | ".join(self.err_tail)))
        if line is None:
            self.p.wait()
            raise RuntimeError("exited rc=%s before its ready line; stderr: %s" % (
                self.p.returncode, " | ".join(self.err_tail)))
        self.cold_s = time.perf_counter() - t0
        self.load_s = None
        for word in line.split():
            if word.startswith("load_s="):
                self.load_s = float(word[len("load_s="):])

    def _pump_out(self):
        for line in iter(self.p.stdout.readline, b""):
            self.out.put(line)
        self.out.put(None)

    def _pump_err(self):
        seen = False
        for raw in iter(self.p.stderr.readline, b""):
            line = raw.decode("utf-8", "replace").rstrip("\n")
            self.err_tail = (self.err_tail + [line])[-10:]
            if not seen and line.startswith("ready"):
                seen = True
                self.ready.put(line)
        if not seen:
            self.ready.put(None)

    def call(self, obj):
        self.p.stdin.write(json.dumps(obj, ensure_ascii=False).encode("utf-8") + b"\n")
        self.p.stdin.flush()
        try:
            line = self.out.get(timeout=self.req_timeout)
        except queue.Empty:
            raise RuntimeError("no answer within %d s" % self.req_timeout)
        if line is None:
            raise RuntimeError("process exited rc=%s; stderr: %s" % (self.p.poll(), " | ".join(self.err_tail)))
        resp = json.loads(line.decode("utf-8"))
        if "error" in resp:
            raise RuntimeError("error answer: %s" % resp["error"])
        return resp

    def embed(self, texts):
        return self.call({"op": "embed", "texts": texts})["vecs"]

    def rerank(self, query, docs):
        return self.call({"op": "rerank", "query": query, "docs": docs})["scores"]

    def _kill(self):
        self.p.kill()
        self.p.wait()

    def close(self):
        """Peak RSS: linux VmHWM read before stdin closes; else getrusage of the waited child (bytes on macOS)."""
        rss_mb, src = None, None
        try:
            with open("/proc/%d/status" % self.p.pid) as f:
                for ln in f:
                    if ln.startswith("VmHWM:"):
                        rss_mb = int(ln.split()[1]) / 1024.0
                        src = "%s VmHWM of the child from /proc/PID/status (KiB), read before stdin closed" % sys.platform
        except OSError:
            pass
        self.p.stdin.close()
        try:
            self.p.wait(timeout=60)
        except subprocess.TimeoutExpired:
            self._kill()
        if rss_mb is None:
            ru = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
            if sys.platform == "darwin":
                rss_mb, src = ru / 1048576.0, "darwin getrusage(RUSAGE_CHILDREN).ru_maxrss after wait (bytes)"
            else:
                rss_mb, src = ru / 1024.0, "%s getrusage(RUSAGE_CHILDREN).ru_maxrss after wait (KiB)" % sys.platform
        return {"rss_mb": rss_mb, "rss_src": src, "rc": self.p.returncode}


def cmd_run(a):
    data = {size: _read_lines(os.path.join(a.data, "texts-%d.ndjson" % size)) for size in SIZES}
    with open(os.path.join(a.data, "rerank.json"), encoding="utf-8") as f:
        rr = json.load(f)
    run = {"kind": "run", "backend": a.backend, "device": a.label or a.device, "batch": a.batch,
           "os": platform.system().lower(), "machine": platform.machine(),
           "cold_s": None, "load_s": None, "bin_bytes": None, "rss_mb": None, "rss_src": None}
    if a.backend == "tei":
        if not (a.tei_embed and a.tei_rerank):
            raise RuntimeError("--backend tei needs --tei-embed and --tei-rerank")
        client = Tei(a.tei_embed, a.tei_rerank, a.req_timeout)
    else:
        if not a.bin:
            raise RuntimeError("--backend %s needs --bin PATH" % a.backend)
        run["bin_bytes"] = os.path.getsize(a.bin)
        client = Proc([a.bin, "--backend", a.backend, "--device", a.device], a.ready_timeout, a.req_timeout)
        run["cold_s"], run["load_s"] = client.cold_s, client.load_s
    records = []
    try:
        only = os.environ.get("BENCH_ONLY", "")  # embed|rerank: one model per process
        esizes = () if only == "rerank" else SIZES
        for size in esizes:  # a size that fails (CUDA out of memory) is reported and skipped, the other sizes still run
            try:
                client.embed(data[size][:2])  # warm-up: 2 texts, not counted
                texts, req_ms, items, vecs, i = data[size][:a.limit] if a.limit else data[size], [], [], [], 0
                for k in batch_cuts(len(texts), a.batch):
                    t = time.perf_counter()
                    v = client.embed(texts[i:i + k])
                    req_ms.append((time.perf_counter() - t) * 1000.0)
                    if len(v) != k:
                        raise RuntimeError("size %d: %d vectors for %d texts" % (size, len(v), k))
                    items.append(k)
                    vecs.extend(v)
                    i += k
            except RuntimeError as e:
                print("run %s %s batch %d size %d FAILED: %s" % (a.backend, a.device, a.batch, size, e), file=sys.stderr)
                continue
            s = summarize(req_ms, items)
            records.append({"kind": "embed", "backend": a.backend, "device": a.label or a.device, "batch": a.batch,
                            "size": size, "n": len(texts), "dim": len(vecs[0]),
                            "req_ms": [round(x, 3) for x in req_ms], "items_per_s": s["items_per_s"],
                            "p50": s["p50"], "p95": s["p95"], "total_s": s["total_s"],
                            "vecs": [f32_b64(v) for v in vecs]})
            print("run %s %s batch %d size %d: %.1f items/s, p50 %.2f p95 %.2f ms/item" % (
                a.backend, a.device, a.batch, size, s["items_per_s"], s["p50"], s["p95"]), file=sys.stderr)
        if only != "embed":
            try:
                client.rerank(rr["query"], rr["docs"])  # warm-up
                times, scores = [], None
                for _ in range(3):
                    t = time.perf_counter()
                    scores = client.rerank(rr["query"], rr["docs"])
                    times.append((time.perf_counter() - t) * 1000.0)
            except RuntimeError as e:  # said out loud: a rerank step that prints nothing reads as a run that never happened
                print("run %s %s batch %d rerank FAILED: %s" % (a.backend, a.device, a.batch, e), file=sys.stderr)
            else:
                records.append({"kind": "rerank", "backend": a.backend, "device": a.label or a.device, "batch": a.batch,
                                "docs": len(rr["docs"]), "ms": times, "median_ms": statistics.median(times),
                                "scores": scores})
                print("run %s %s batch %d rerank %d docs: median %.1f ms" % (
                    a.backend, a.device, a.batch, len(rr["docs"]), statistics.median(times)), file=sys.stderr)
    finally:
        run.update(client.close())
        # Written on a failure too: a later size that times out must not erase the sizes already measured.
        _write_lines(a.out, [run] + records)
    return 0


def load_results(path):
    res = {"path": os.path.realpath(path), "run": None, "embed": {}, "rerank": None}
    for rec in _read_lines(path):
        kind = rec.get("kind")
        if kind == "run":
            res["run"] = rec
        elif kind == "embed":
            res["embed"][rec["size"]] = rec
        elif kind == "rerank":
            res["rerank"] = rec
    if res["run"] is None:
        raise RuntimeError("%s: no run record" % path)
    return res


def cmd_table(a):
    ref = load_results(a.tei) if a.tei else None
    runs = [ref if ref is not None and os.path.realpath(p) == ref["path"] else load_results(p) for p in a.runs]
    md = table_md(ref, runs)
    sys.stdout.write(md)
    if a.md:
        with open(a.md, "w", encoding="utf-8") as f:
            f.write(md)
    return 0


def main(argv):
    ap = argparse.ArgumentParser(prog="embed_bench.py", description=__doc__.splitlines()[0])
    sub = ap.add_subparsers(dest="cmd")
    g = sub.add_parser("gen", help="made-up fixtures: DIR/texts-<size>.ndjson, DIR/rerank.json, DIR/gen.json")
    g.add_argument("--out", required=True, metavar="DIR")
    g.add_argument("--tei", metavar="URL", help="TEI embed URL: count tokens with its /tokenize and calibrate")
    g.add_argument("--seed", type=int, default=1)
    r = sub.add_parser("run", help="one backend x one batch over the fixtures -> results NDJSON")
    r.add_argument("--backend", required=True, choices=("candle", "ort", "mlx", "tei"))
    r.add_argument("--bin", metavar="PATH", help="the chatlog-embed binary (candle, ort)")
    r.add_argument("--device", default="cpu", help="cpu|metal|coreml for the binary; a label for tei")
    r.add_argument("--label", default="", help="name shown in the table's device column instead of --device (e.g. metal+sdpa)")
    r.add_argument("--batch", type=int, required=True)
    r.add_argument("--data", required=True, metavar="DIR")
    r.add_argument("--out", required=True, metavar="FILE")
    r.add_argument("--tei-embed", metavar="URL")
    r.add_argument("--tei-rerank", metavar="URL")
    r.add_argument("--ready-timeout", type=int, default=1800, help="seconds to wait for the ready line (model download)")
    r.add_argument("--req-timeout", type=int, default=120, help="seconds per request")
    r.add_argument("--limit", type=int, default=0, help="only the first N texts per size (0: all); a slow CPU backend needs it")
    t = sub.add_parser("table", help="markdown table of results files, parity vs the TEI file")
    t.add_argument("--tei", metavar="FILE", help="the TEI results file (the parity reference)")
    t.add_argument("--runs", nargs="+", required=True, metavar="FILE")
    t.add_argument("--md", metavar="FILE", help="also write the table here")
    sub.add_parser("selftest", help="offline tests of the pure parts")
    a = ap.parse_args(argv[1:])
    cmds = {"gen": cmd_gen, "run": cmd_run, "table": cmd_table, "selftest": cmd_selftest}
    if a.cmd not in cmds:
        ap.print_help(sys.stderr)
        return 2
    try:
        return cmds[a.cmd](a)
    except (RuntimeError, OSError, ValueError) as e:
        print("embed_bench.py %s: %s" % (a.cmd, e), file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
