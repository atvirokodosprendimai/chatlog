// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"errors"
	"io/fs"
	"os"
)

// onStop is the Stop: with the compact-now marker of pane's session, removes it and types /compact into pane after
// Settings.Compact(), from a detached typist, so the turn that wrote the memory ends first. It never blocks; a name that
// breaks the rule or no marker does nothing.
func onStop(in HookIn, pane string) (HookOut, error) {
	name, err := in.Tmux.SessionOf(pane)
	if err != nil {
		return HookOut{}, err
	}
	if !ValidName(name) {
		return HookOut{}, nil
	}
	if err := os.Remove(MarkerFile(in.Dir, name)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return HookOut{}, nil
		}
		return HookOut{}, err
	}
	return HookOut{}, in.Tmux.TypeLater(TypeIn{Target: pane, Lines: []Line{{After: in.Settings.Compact(), Text: "/compact"}}})
}
