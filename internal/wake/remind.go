// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake/domain"
)

// MaxReminders is how many owed situations a prompt names; the rest are counted.
const MaxReminders = 3

// Reminder is the line an owed situation puts on a prompt: short, naming the command that loads and the key that finishes
// (under the situations role). It says in a line what Report.Outline and Answer say in full (read every page, answer with
// the LOADED line, write the done key).
func Reminder(roles system.Roles, a know.Arm, dir string) string {
	return domain.Reminder(domain.ReminderIn{Arm: armOf(roles, a), Dir: dir, Text: notDoneText(roles)}).Line
}

// Reminders is RemindersFor with the default roles.
func Reminders(arms []know.Arm, dir string) string { return RemindersFor(system.Roles{}, arms, dir) }

// RemindersFor is the lines for the owed situations, the first MaxReminders, then a count of the rest; "" when nothing is
// owed.
func RemindersFor(roles system.Roles, arms []know.Arm, dir string) string {
	in := domain.RemindersIn{Dir: dir, SituationsPrefix: roles.Prefix("situations"), Max: MaxReminders, NotDone: notDoneText(roles),
		MoreOwed: func(vars map[string]string) string { return roles.Text("wake-more-owed", vars) }}
	for _, a := range arms {
		in.Arms = append(in.Arms, armOf(roles, a))
	}
	return domain.Reminders(in).Text
}

// notDoneText fills the system text wake-not-done from roles.
func notDoneText(roles system.Roles) func(vars map[string]string) string {
	return func(vars map[string]string) string { return roles.Text("wake-not-done", vars) }
}

// DumpDir is where `chatlog wake --dump` puts a project's pages, and where the reminder tells the session to look: one per
// user and project, not per session (two sessions of one project share it and write the same pages, one at a time). The
// user is in the name so that another user cannot hold the name in a shared temp dir.
func DumpDir(project string) string {
	sum := sha1.Sum([]byte(project))
	return filepath.Join(os.TempDir(), fmt.Sprintf("chatlog-wake-%d-%s", os.Getuid(), hex.EncodeToString(sum[:4])))
}
