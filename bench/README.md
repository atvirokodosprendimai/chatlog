# embed bench: a local bge-m3 + bge-reranker-v2-m3 against TEI

A PoC measurement, nothing more: the numbers decide whether chatlog gets a local embedder (and which one) before any
architecture is written. `embed/` builds `chatlog-embed` (stdin NDJSON in, stdout NDJSON out) with three backends:
candle (feature `candle`, `metal` on macOS), ONNX Runtime (feature `ort`, `coreml` on macOS) and, on macOS arm64 only, MLX
through mlx-rs (feature `mlx`, `--backend mlx --device gpu`). The reference is TEI.

## The one command for a Mac (Apple silicon)

Needs Rust (`rustup`, cargo on PATH) and python3; the first run downloads about 9 GB of model files into the
Hugging Face cache (`~/.cache/huggingface`) and builds twice (a few minutes each).

```sh
bench/embed-bench.sh --build metal --limit 20 --out /tmp/eb-metal && bench/embed-bench.sh --build coreml --limit 20 --out /tmp/eb-coreml
```

It prints two tables (candle on Metal, ort on CoreML), each with the TEI rows beside them, and writes them to
`/tmp/eb-metal/table.md` and `/tmp/eb-coreml/table.md`. Drop `--limit 20` for all 100 texts per size if the 4000-token
rows are fast. If the TEI addresses (`--tei-embed`, `--tei-rerank`, defaults on localhost) are not reachable,
add `--no-tei`: the speed rows stay, the parity columns go.

## What a row says

- size: the texts' length in tokens (~64, ~512, ~2048, ~4000; chatlog's chunk limit is 4000), batch: texts per request.
- items/s, p50 and p95 ms per item; cold start s = spawn to the `ready` line (both models loaded from the cache).
- binary MB, peak RSS MB (linux: VmHWM; macOS: the child's max resident size).
- cosine vs TEI: min / mean over the same texts in the same order; under 0.999 is flagged.
- rerank: one query against 20 docs, the order vs TEI, the max score difference, the median ms.

The texts are made up by `embed_bench.py gen` from a fixed seed (no real text).

## Other runs

```sh
bench/embed-bench.sh --help
bench/embed-bench.sh --tei-only                                      # TEI alone
bench/embed-bench.sh --build candle --limit 10                       # candle on CPU
bench/embed-bench.sh --build cuda --limit 10                         # candle on an NVIDIA GPU (CUDA toolkit; ort-cuda for ort)
bench/embed-bench.sh --bin embed/target/release/chatlog-embed --backend candle,ort --limit 10   # one binary, both
python3 bench/embed_bench.py selftest                                # offline tests of the pure parts
```

No published results here: run the bench and read the table it prints.
