#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (C) 2026 Atviro kodo sprendimai
#
# Make chatlog the memory of a Hermes profile, beside Claude Code on the same server and store.
#
#   packaging/hermes-plugin/install.sh [--keep-builtin] [--dry-run]
#
# 1. copies packaging/hermes-plugin/chatlog/ to $HERMES_HOME/plugins/chatlog/ (an old copy goes to
#    $HERMES_HOME/backups/ first);
# 2. backs up config.yaml, then through `hermes config set`: memory.provider chatlog, and the built-in
#    MEMORY.md / USER.md store off, so chatlog is the only memory store (--keep-builtin leaves it on; the
#    provider then mirrors its writes into chatlog notes);
# 3. mounts the chatlog MCP server (chat_search, kv_*) when the profile has none;
# 4. prints `hermes memory status`.
# Nothing of chatlog itself changes: no Claude Code setting, hook or MCP entry, no data.
set -euo pipefail

keep_builtin=0 dry=0
for a in "$@"; do
	case "$a" in
	--keep-builtin) keep_builtin=1 ;;
	--dry-run) dry=1 ;;
	-h | --help) sed -n '5,16p' "$0"; exit 0 ;;
	*) echo "install.sh: unknown argument $a" >&2; exit 2 ;;
	esac
done

here=$(cd "$(dirname "$0")" && pwd)
home=${HERMES_HOME:-$HOME/.hermes}
stamp=$(date -u +%Y%m%dT%H%M%SZ)
run() { if [ "$dry" = 1 ]; then echo "would: $*"; else "$@"; fi; }

command -v hermes >/dev/null || { echo "install.sh: hermes is not on PATH" >&2; exit 1; }
chatlog_bin=$(command -v chatlog || true)
[ -n "$chatlog_bin" ] || { echo "install.sh: chatlog is not on PATH (the provider checks for it)" >&2; exit 1; }
[ -d "$home" ] || { echo "install.sh: no Hermes home at $home" >&2; exit 1; }

run mkdir -p "$home/backups" "$home/plugins"
if [ -d "$home/plugins/chatlog" ]; then
	run cp -a "$home/plugins/chatlog" "$home/backups/chatlog-plugin-$stamp"
	run rm -rf "$home/plugins/chatlog"
fi
run mkdir -p "$home/plugins/chatlog"
run cp "$here/chatlog/__init__.py" "$here/chatlog/plugin.yaml" "$here/chatlog/README.md" "$home/plugins/chatlog/"

[ -f "$home/config.yaml" ] && run cp -a "$home/config.yaml" "$home/backups/config.yaml.$stamp"
run hermes config set memory.provider chatlog
if [ "$keep_builtin" = 0 ]; then
	run hermes config set memory.memory_enabled false
	run hermes config set memory.user_profile_enabled false
fi
if [ -z "$(timeout 30 hermes config get mcp_servers.chatlog.command 2>/dev/null || true)" ]; then
	run hermes mcp add chatlog --command "$chatlog_bin" --args mcp
fi

if ! timeout 10 chatlog doctor 2>/dev/null | grep -q "hermes" && ! grep -qs '"hermes"' "${XDG_CONFIG_HOME:-$HOME/.config}/chatlog/config.json"; then
	echo "chatlog does not read this profile's conversations yet (the provider keeps a note per turn meanwhile):"
	echo "  HERMES_HOME=$home chatlog install --hermes && chatlog server --stop   # the next chatlog mcp or server start reads it"
fi
echo "backups: $home/backups/*-$stamp ($home/backups/config.yaml.$stamp)"
if timeout 30 hermes gateway status 2>/dev/null | grep -q 'is running'; then
	echo "a running Hermes gateway keeps the plugin it loaded: restart it to load this one (hermes gateway stop; the next chat starts it)"
fi
[ "$dry" = 1 ] || timeout 60 hermes memory status
