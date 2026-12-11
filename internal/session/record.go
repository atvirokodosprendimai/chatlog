// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

// onSessionStart is the SessionStart: records the session id under the name of the tmux session pane is in (step 03).
func onSessionStart(in HookIn, pane, id string) (HookOut, error) { return HookOut{}, nil }
