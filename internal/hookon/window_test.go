// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The store's rows map into the domain's: a delete is a row with DeletedAt, whatever its value; the rules of the count are
// tested in internal/hookon/domain.
func TestWindowedMapsTheStoreRows(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	row := func(m int, v string) store.KV {
		return store.KV{Key: "k", Value: v, Time: t0.Add(time.Duration(m) * time.Minute)}
	}
	gone := row(50, "5")
	at := gone.Time
	gone.DeletedAt = &at
	rows := []store.KV{row(0, "3"), row(40, "5"), gone, row(60, "6")}
	if got := Windowed(rows, t0.Add(30*time.Minute), false); got != 6 {
		t.Fatalf("the delete starts again: %d, want 6", got)
	}
	if got := Windowed(rows[:2], t0.Add(30*time.Minute), false); got != 2 {
		t.Fatalf("without the delete: %d, want 2", got)
	}
}

// window reads on a reading note from 1s to 720h, is bad on a move (as count is) and on any other value, and a hit's
// count is read apart per (key, window): two notes on one key, one whole and one windowed, get each their own.
func TestAWindowIsReadOnAReadingNoteAndCountedApart(t *testing.T) {
	for _, c := range []struct {
		value, action string
		bad           bool
	}{
		{"1h", "say x", false}, {"1s", "say x", false}, {"720h", "say x", false}, {"90m", "say x", false},
		{"999ms", "say x", true}, {"721h", "say x", true}, {"0", "say x", true}, {"-1h", "say x", true}, {"an hour", "say x", true},
		{"1h", "inc", true}, {"1h", "dec", true}, {"1h", "reset", true},
	} {
		got := Parse(ParseIn{KVs: kvs("hook/on/posttool/w", "on", "hook/on/posttool/w/window", c.value, "hook/on/posttool/w/action", c.action)})
		bad := slices.Equal(got.Bad, []string{"hook/on/posttool/w/window"}) && len(got.Notes) == 0
		ok := len(got.Bad) == 0 && len(got.Notes) == 1 && got.Notes[0].Window > 0
		if c.bad && !bad || !c.bad && !ok {
			t.Errorf("window %q on %q: bad %v, got %+v", c.value, c.action, c.bad, got)
		}
	}
	ns := notes(t, "hook/on/posttool/all", "on", "hook/on/posttool/all/counter", "fail", "hook/on/posttool/all/action", "say all x{count}",
		"hook/on/posttool/hour", "on", "hook/on/posttool/hour/counter", "fail", "hook/on/posttool/hour/window", "1h", "hook/on/posttool/hour/count", "2",
		"hook/on/posttool/hour/action", "say hour x{count}",
		"hook/on/posttool/hour2", "on", "hook/on/posttool/hour2/counter", "fail", "hook/on/posttool/hour2/window", "60m", "hook/on/posttool/hour2/action", "say hour2 x{count}",
		"hook/on/posttool/day", "on", "hook/on/posttool/day/counter", "fail", "hook/on/posttool/day/window", "24h", "hook/on/posttool/day/action", "say day x{count}")
	m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go test ./x"), Session: "s1", Notes: ns})
	key := "counter/hook/fail/s1/" + sha16("go test ./x")
	if want := []Read{rd(key, time.Hour), rd(key, 24*time.Hour)}; !slices.Equal(m.Keys, []string{key}) || !slices.Equal(m.Windows, want) {
		t.Fatalf("keys %v windows %v, want [%s] %v", m.Keys, m.Windows, key, want)
	}
	a := Act(ActIn{Hits: m.Hits, Counts: map[string]int64{key: 9}, Windowed: map[Read]int64{rd(key, time.Hour): 1, rd(key, 24*time.Hour): 4}})
	h := sha16("go test ./x")
	if want := []Fired{fired("posttool", "all", "say", h, 9), fired("posttool", "day", "say", h, 4), fired("posttool", "hour2", "say", h, 1)}; a.Context != "all x9\nday x4\nhour2 x1" || !slices.Equal(a.Fired, want) {
		t.Fatalf("each note its own count (hour: 1 under its count 2): %q %v", a.Context, a.Fired)
	}
	if m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go test ./x"), Session: "no session", Notes: ns}); len(m.Windows) != 0 || len(m.Keys) != 0 {
		t.Fatalf("no session, no counter: nothing to read: %v %v", m.Windows, m.Keys)
	}
	if strings.Contains(Act(ActIn{Hits: m.Hits, Counts: map[string]int64{key: 9}}).Context, "hour2 x9") {
		t.Fatalf("a windowed note never reads the whole total")
	}
}
