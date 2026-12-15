// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/atvirokodosprendimai/chatlog/internal/session/domain"
)

// onStop is the Stop: with the compact-now marker of pane's session, removes it and types /compact into pane after
// Settings.Compact(), from a detached typist, so the turn that wrote the memory ends first. It never blocks; a name that
// breaks the rule or no marker does nothing, and with no marker at all in the state dir tmux is not asked. A marker
// older than Settings.Fresh() (its session ended before its Stop) is removed and nothing is typed. When the typist
// cannot start, the marker is put back, so the next Stop tries again.
func onStop(in HookIn, pane string) (HookOut, error) {
	if m, _ := filepath.Glob(filepath.Join(in.Dir, "*.compact")); len(m) == 0 {
		return HookOut{}, nil
	}
	name, err := in.Tmux.SessionOf(pane)
	if err != nil {
		return HookOut{}, err
	}
	if !ValidName(name) {
		return HookOut{}, nil
	}
	p := MarkerFile(in.Dir, name)
	fi, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return HookOut{}, nil
	}
	if err != nil {
		return HookOut{}, err
	}
	// the remove is the claim: of two Stops at once only one removes it
	if err := os.Remove(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return HookOut{}, nil
		}
		return HookOut{}, err
	}
	s := domain.Stop(domain.StopIn{Now: in.Now, ModTime: fi.ModTime(), Fresh: in.Settings.Fresh(), Delay: in.Settings.Compact(), Compact: in.Roles.Text("compact-command", nil)})
	if s.Stale {
		return HookOut{}, nil
	}
	if err := in.Tmux.TypeLater(TypeIn{Target: pane, Lines: s.Lines}); err != nil {
		return HookOut{}, errors.Join(err, writeWhole(p, nil))
	}
	return HookOut{}, nil
}
