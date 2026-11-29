#!/usr/bin/env bash
# compat-old.sh OLD_REV: the files a new chatlog writes (install, seed, wake list, wake.json, gate notes, hook rows, a
# dump with its manifest) must keep an older chatlog working: every command of the binary built from OLD_REV is run on
# the same home, data dir and config, and none may refuse the config or the data. Exit 0 = compatible.
#   scripts/compat-old.sh 5c70a56
set -euo pipefail
rev=${1:?usage: compat-old.sh OLD_REV}
repo=$(cd "$(dirname "$0")/.." && pwd)
w=$(mktemp -d /tmp/chatlog-compat.XXXX)
trap 'rm -rf "$w"' EXIT
mkdir -p "$w/old-src" "$w/home" "$w/bin"
git -C "$repo" archive "$rev" | tar -x -C "$w/old-src"
(cd "$w/old-src" && timeout 300 go build -o "$w/bin/old" ./cmd/chatlog)
(cd "$repo" && timeout 300 go build -o "$w/bin/new" ./cmd/chatlog)
unset XDG_CONFIG_HOME XDG_DATA_HOME XDG_RUNTIME_DIR CLAUDE_CONFIG_DIR CHATLOG_CONFIG CHATLOG_DIR CHATLOG_SOCKET CHATLOG_PROJECT
export HOME="$w/home" CHATLOG_AUTOSTART=0
cd "$HOME"
fail=0
new() { timeout 60 "$w/bin/new" "$@"; }
old() { timeout 60 "$w/bin/old" "$@"; }

# what a new install leaves: settings, MCP entry, skill, hermes.json, starter notes, the wake list, wake.json, gate notes, hook rows
mkdir -p .config/chatlog .claude .hermes
new install --hermes --bin "$w/bin/new" >/dev/null
test -s .config/chatlog/hermes.json || { echo "FAIL new install --hermes wrote no hermes.json"; exit 1; }
new seed >/dev/null
printf '%s\n' 'file ~/notes.md' 'prefix rule/' 'prefix known/ fresh=72h linked=now/,waits/' 'step chat: chat_tail' 'note sit/wake wake | load the list' 'note sit/wake/on/1 startup|compact|clear' > list.txt
printf 'one\ntwo\n' > notes.md
new wake load list.txt >/dev/null
printf '%s\n' '{"wake":{"chat_bytes":20000,"max_bytes":380000,"commands":[{"name":"echo","argv":["echo","state"]}]}}' > .config/chatlog/wake.json
printf '%s\n' '{"hooks":{"off":["time","tools","ingest","recall","notes","prompt","karma","check","context"]}}' > .config/chatlog/config.json
ev() { printf '{"session_id":"s1","cwd":"%s"%s}' "$HOME" "$1"; }
for e in SessionStart UserPromptSubmit PreToolUse PostToolUse Stop; do
	ev ',"source":"compact","prompt":"hi","tool_name":"Edit","tool_use_id":"t1","tool_input":{}' | new hook "$e" >/dev/null
done
printf '%s\n' '{}' > .config/chatlog/config.json
new wake --dump "$w/dump" >/dev/null
new wake done --dir "$w/dump" "LOADED compat" >/dev/null

refused() { grep -qiE 'does not read as chatlog|not a piece|unknown field|panic'; }
check() { # check NAME WANT-EXIT-0(1|0) ARGS...: run the old binary; its output must not refuse the config or the data
	local name=$1 must=$2; shift 2
	local out rc=0
	out=$(old "$@" 2>&1 </dev/null) || rc=$?
	if printf '%s' "$out" | refused || { [ "$must" = 1 ] && [ $rc != 0 ]; }; then
		echo "FAIL old $name (exit $rc): $(printf '%s' "$out" | head -3)"; fail=1
	else
		echo "ok   old $name (exit $rc)"
	fi
}
# the check must be able to fail: a config.json key the old binary does not know is refused by it
printf '%s\n' '{"wake":{}}' > .config/chatlog/config.json
sout=$(old events 2>&1 || true)
if printf "%s" "$sout" | refused; then echo "ok   selftest: the old binary refuses a config.json with a key it does not know"
else echo "FAIL selftest: the refusal is not seen, so the checks below prove nothing"; fail=1; fi
printf '%s\n' '{}' > .config/chatlog/config.json
check help 1 help
check instructions 1 instructions
check "instructions --core" 1 instructions --core
check status 0 status                     # needs a server: may fail to connect, never on the config
check search 0 search hello
check events 1 events
check export 1 export
check project 1 project
check "project ls" 1 project ls
check wake 1 wake
check "wake --dump" 1 wake --dump "$w/dump-old"
check "wake --digest" 1 wake --digest --kind clear
check "wake load --dry-run" 1 wake load --dry-run list.txt
check "seed --dry-run" 1 seed --dry-run
check "ingest --all" 1 ingest --all
check "install --dry-run" 1 install --dry-run --bin "$w/bin/old"
check doctor 0 doctor                     # its own checks may fail here (no server, no history); the config must load
check "server --once" 1 server --once
check eval 0 eval /dev/null
check "forget --help" 1 forget --help
check "import-aam --help" 1 import-aam --help
for e in SessionStart UserPromptSubmit PreToolUse PostToolUse Stop SubagentStop PreCompact SessionEnd; do
	out=$(ev ',"source":"compact","prompt":"hi","tool_name":"Edit","tool_use_id":"t2","tool_input":{}' | old hook "$e" 2>&1) || { echo "FAIL old hook $e exited non-zero"; fail=1; continue; }
	if [ -f "$HOME/.local/share/chatlog/hooks.log" ] && grep -qiE 'config|unknown field' "$HOME/.local/share/chatlog/hooks.log"; then
		echo "FAIL old hook $e logged: $(tail -1 "$HOME/.local/share/chatlog/hooks.log")"; fail=1
	else echo "ok   old hook $e"; fi
done
[ $fail = 0 ] && echo "compat ok: chatlog $rev works on what this chatlog wrote" || echo "compat FAILED"
exit $fail
