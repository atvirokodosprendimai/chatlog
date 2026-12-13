#!/usr/bin/env bash
# embed-bench.sh: one command for a whole embed bench run.
# Pipe: gen (made-up fixtures) -> run per backend x batch (results NDJSON) -> table (markdown).
# bash 3.2 compatible (macOS): no associative arrays, no mapfile, no GNU-only flags.
set -u

usage() {
	cat <<'EOF'
usage: bench/embed-bench.sh [--bin PATH | --build candle|ort|metal|coreml|cuda|ort-cuda] [--backend candle|ort|candle,ort]
                            [--device cpu|metal|coreml|cuda] [--batches "1 4"] [--seed N]
                            [--tei-embed URL] [--tei-rerank URL] [--no-tei | --tei-only] [--limit N] [--out DIR]

Runs gen once, then embed_bench.py run for each backend asked x each batch (and TEI x each batch as the
parity reference), then prints one markdown table and writes it to OUT/table.md.

  --bin PATH         a built chatlog-embed binary (nothing is built by default)
  --build FEATURE    cargo build --release --features FEATURE in embed/, then use embed/target/release/chatlog-embed
                     (candle, metal and cuda run the candle backend; ort, coreml and ort-cuda the ort backend)
  --backend LIST     which backends of the binary to run (default: from --build; needed with --bin)
  --device D         cpu (default), metal, coreml or cuda (default from --build: metal, coreml, cuda, ort-cuda)
  --batches "1 4"    batch sizes (default "1 4": chatlog embeds one text per call; a small CPU or GPU takes 4 at most)
  --tei-embed URL    TEI bge-m3 (default http://127.0.0.1:13434)
  --tei-rerank URL   TEI bge-reranker-v2-m3 (default http://127.0.0.1:12434)
  --no-tei           skip TEI: no reference rows, no parity, tokens by the byte estimate
  --tei-only         TEI rows only, no binary (TEI numbers include the network)
  --limit N          only the first N texts of each size (default all 100); parity compares the same N
  --out DIR          where fixtures, results and table.md go (default a new mktemp dir)
  -h, --help         this text
EOF
}

die() {
	echo "embed-bench.sh: $*" >&2
	exit 2
}

need() {
	[ "$2" -ge 2 ] || die "$1 needs a value (see --help)"
}

HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/.." && pwd)
PY=${PYTHON:-python3}
BIN=""
BUILD=""
BACKENDS=""
DEVICE=""
BATCHES="1 4"
SEED=1
LIMIT=0
TEI_EMBED="http://127.0.0.1:13434"
TEI_RERANK="http://127.0.0.1:12434"
NO_TEI=0
TEI_ONLY=0
OUT=""

while [ $# -gt 0 ]; do
	case "$1" in
	--bin) need "$1" $#; BIN=$2; shift 2 ;;
	--build) need "$1" $#; BUILD=$2; shift 2 ;;
	--backend) need "$1" $#; BACKENDS=$2; shift 2 ;;
	--device) need "$1" $#; DEVICE=$2; shift 2 ;;
	--batches) need "$1" $#; BATCHES=$2; shift 2 ;;
	--seed) need "$1" $#; SEED=$2; shift 2 ;;
	--tei-embed) need "$1" $#; TEI_EMBED=$2; shift 2 ;;
	--tei-rerank) need "$1" $#; TEI_RERANK=$2; shift 2 ;;
	--no-tei) NO_TEI=1; shift ;;
	--tei-only) TEI_ONLY=1; shift ;;
	--limit) need "$1" $#; LIMIT=$2; shift 2 ;;
	--out) need "$1" $#; OUT=$2; shift 2 ;;
	-h | --help) usage; exit 0 ;;
	*) die "unknown argument: $1 (see --help)" ;;
	esac
done

if [ "$TEI_ONLY" = 1 ]; then
	[ "$NO_TEI" = 0 ] || die "--tei-only and --no-tei exclude each other"
	[ -z "$BIN$BUILD$BACKENDS" ] || die "--tei-only runs no binary: drop --bin, --build and --backend"
else
	case "$BUILD" in
	"") ;;
	candle) BACKENDS=${BACKENDS:-candle} ;;
	metal) BACKENDS=${BACKENDS:-candle}; DEVICE=${DEVICE:-metal} ;;
	ort) BACKENDS=${BACKENDS:-ort} ;;
	coreml) BACKENDS=${BACKENDS:-ort}; DEVICE=${DEVICE:-coreml} ;;
	cuda) BACKENDS=${BACKENDS:-candle}; DEVICE=${DEVICE:-cuda} ;;
	ort-cuda) BACKENDS=${BACKENDS:-ort}; DEVICE=${DEVICE:-cuda} ;;
	*) die "--build takes candle, ort, metal, coreml, cuda or ort-cuda, not $BUILD" ;;
	esac
	[ -n "$BIN$BUILD" ] || die "give --bin PATH or --build FEATURE (or --tei-only)"
	[ -z "$BIN" ] || [ -z "$BUILD" ] || die "give --bin or --build, not both"
	[ -n "$BACKENDS" ] || die "--bin needs --backend candle|ort|candle,ort"
fi
DEVICE=${DEVICE:-cpu}
BACKENDS=$(echo "$BACKENDS" | tr ',' ' ')
for b in $BACKENDS; do
	case "$b" in candle | ort) ;; *) die "unknown backend: $b" ;; esac
done

if [ -z "$OUT" ]; then
	OUT=$(mktemp -d "${TMPDIR:-/tmp}/embed-bench.XXXXXX") || die "mktemp failed"
fi
mkdir -p "$OUT" || die "cannot make $OUT"
echo "embed-bench: out $OUT"

if [ -n "$BUILD" ]; then
	echo "embed-bench: cargo build --release --features $BUILD (in embed/)"
	(cd "$ROOT/embed" && cargo build --release --features "$BUILD") || die "cargo build failed"
	BIN="$ROOT/embed/target/release/chatlog-embed"
fi
if [ -n "$BIN" ]; then
	[ -x "$BIN" ] || die "not an executable: $BIN"
fi

probe() { # $1 = base URL; TEI answers GET /info
	code=$(curl -s --max-time 15 -o /dev/null -w '%{http_code}' "$1/info")
	[ "$code" = 200 ] || die "TEI at $1 did not answer /info (http $code); --no-tei skips TEI and parity"
}
GEN_TEI=""
if [ "$NO_TEI" = 0 ]; then
	probe "$TEI_EMBED"
	probe "$TEI_RERANK"
	GEN_TEI="--tei $TEI_EMBED"
fi

# shellcheck disable=SC2086 # GEN_TEI is empty or two words
"$PY" "$HERE/embed_bench.py" gen --out "$OUT/data" --seed "$SEED" $GEN_TEI || die "gen failed"

RUNS=()
REF=""
FAILED=0
run_one() { # $1 backend, $2 batch, $3 out file, then extra args
	backend=$1 batch=$2 file=$3
	shift 3
	echo "embed-bench: run $backend batch $batch"
	if "$PY" "$HERE/embed_bench.py" run --backend "$backend" --batch "$batch" --limit "$LIMIT" --data "$OUT/data" --out "$file" "$@"; then
		RUNS+=("$file")
	else
		echo "embed-bench: run $backend batch $batch FAILED" >&2
		FAILED=1
	fi
}
for batch in $BATCHES; do
	if [ "$NO_TEI" = 0 ]; then
		run_one tei "$batch" "$OUT/tei-b$batch.ndjson" --device remote --tei-embed "$TEI_EMBED" --tei-rerank "$TEI_RERANK"
		if [ -z "$REF" ] && [ -f "$OUT/tei-b$batch.ndjson" ]; then
			REF="$OUT/tei-b$batch.ndjson"
		fi
	fi
	for b in $BACKENDS; do
		run_one "$b" "$batch" "$OUT/$b-$DEVICE-b$batch.ndjson" --bin "$BIN" --device "$DEVICE"
	done
done

[ ${#RUNS[@]} -gt 0 ] || die "no run finished"
if [ -n "$REF" ]; then
	"$PY" "$HERE/embed_bench.py" table --tei "$REF" --runs "${RUNS[@]}" --md "$OUT/table.md" || die "table failed"
else
	"$PY" "$HERE/embed_bench.py" table --runs "${RUNS[@]}" --md "$OUT/table.md" || die "table failed"
fi
echo "embed-bench: table written to $OUT/table.md"
[ "$FAILED" = 0 ] || die "one or more runs failed (see above)"
