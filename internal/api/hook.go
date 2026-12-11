// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import "encoding/json"

// HookPath is the endpoint a `chatlog hook` call forwards its event to (POST): the server runs the one hook handler
// (hook.Run) on its own store and answers what the hook prints. A server from before it answers 404: the client then
// handles the event on its own store, as before (cmd/chatlog/hooksock_words.md).
const HookPath = "/hook"

// HookRequest is one hook event as `chatlog hook EVENT` read it, forwarded whole. A new endpoint: an unknown field is
// refused, so a misspelt one never runs as its default.
type HookRequest struct {
	// Event is the event named on the hook's command line; "" takes the one in Input, as hook.Run does.
	Event string `json:"event"`
	// Input is the hook's stdin as Claude Code wrote it, untouched.
	Input json.RawMessage `json:"input"`
	// Project is the project key the client resolved from Input's cwd on its own host (project.Resolve: the root
	// commit of the repository, "path:<root>" without one, or CHATLOG_PROJECT as given); "" lets the server resolve
	// the cwd itself, which only works when the cwd exists where the server runs.
	Project string `json:"project,omitempty"`
	// KnowHook and Entrypoint are CHATLOG_KNOW_HOOK and CLAUDE_CODE_ENTRYPOINT as the client's environment holds them:
	// the knowledge piece reads them, and they are the session's, not the server's.
	KnowHook   string `json:"know_hook,omitempty"`
	Entrypoint string `json:"entrypoint,omitempty"`
}

// HookAnswer is what the hook prints: Out byte for byte as hook.Run wrote it on the server ("" prints nothing).
type HookAnswer struct {
	Out string `json:"out"`
}

// hookMax bounds the body of one /hook: hook.Run reads at most 64 MiB of input, plus room for the envelope.
const hookMax = 64<<20 + 1<<20
