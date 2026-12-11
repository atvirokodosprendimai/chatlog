// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

// onSessionStart is the SessionStart: records the session id under the name of the tmux session pane is in, written
// whole, so a later start in that tmux session (also a /clear, which gives a new id) replaces it. A name or an id of
// the wrong shape records nothing and is no error; a tmux answer that fails is returned for the hook's log. It never
// blocks.
func onSessionStart(in HookIn, pane, id string) (HookOut, error) {
	name, err := in.Tmux.SessionOf(pane)
	if err != nil {
		return HookOut{}, err
	}
	if !ValidName(name) || !ValidID(id) {
		return HookOut{}, nil
	}
	return HookOut{}, writeWhole(IDFile(in.Dir, name), []byte(id+"\n"))
}
