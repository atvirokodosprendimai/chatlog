// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A window counts the events of the last DUR from the key's rows (hookon_words.md, "window DUR"): the owner's example,
// events at t0, t0+40m, t0+70m, t0+80m read at t0+90m with a window of 1h count 3; a reset at t0+75m leaves 1.
func TestAWindowCountsOnlyTheEventsOfItsLastDuration(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	row := func(m int, v string) store.KV {
		return store.KV{Key: "k", Value: v, Time: t0.Add(time.Duration(m) * time.Minute)}
	}
	gone := func(m int) store.KV {
		r := row(m, "")
		at := r.Time
		r.DeletedAt = &at
		return r
	}
	since := t0.Add(90 * time.Minute).Add(-time.Hour)
	for _, c := range []struct {
		name string
		rows []store.KV
		want int64
	}{
		{"four incs, the first older than the hour", []store.KV{row(0, "1"), row(40, "2"), row(70, "3"), row(80, "4")}, 3},
		{"a reset at 75m starts again", []store.KV{row(0, "1"), row(40, "2"), row(70, "3"), row(75, "0"), row(80, "1")}, 1},
		{"no rows", nil, 0},
		{"only older rows", []store.KV{row(0, "1"), row(10, "2")}, 0},
		{"a row stamped at since counts", []store.KV{row(0, "1"), row(30, "2")}, 1},
		{"a dec takes one back", []store.KV{row(0, "1"), row(40, "2"), row(70, "3"), row(80, "2")}, 1},
		{"an inc of 5 counts 5", []store.KV{row(0, "1"), row(40, "6")}, 5},
		{"a delete starts again", []store.KV{row(0, "1"), row(40, "2"), gone(50), row(60, "1")}, 1},
		{"a text value starts again", []store.KV{row(40, "2"), row(50, "abc"), row(60, "0"), row(70, "1")}, 1},
		{"a dec of an older event never goes below 0", []store.KV{row(0, "3"), row(40, "2"), row(50, "3")}, 1},
		{"a value with spaces reads as the counter does", []store.KV{row(0, " 1 "), row(40, " 3")}, 2},
	} {
		if got := Windowed(c.rows, since, false); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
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
	if want := []Read{{key, time.Hour}, {key, 24 * time.Hour}}; !slices.Equal(m.Keys, []string{key}) || !slices.Equal(m.Windows, want) {
		t.Fatalf("keys %v windows %v, want [%s] %v", m.Keys, m.Windows, key, want)
	}
	a := Act(ActIn{Hits: m.Hits, Counts: map[string]int64{key: 9}, Windowed: map[Read]int64{{key, time.Hour}: 1, {key, 24 * time.Hour}: 4}})
	h := sha16("go test ./x")
	if want := []Fired{{"posttool", "all", "say", h, 9}, {"posttool", "day", "say", h, 4}, {"posttool", "hour2", "say", h, 1}}; a.Context != "all x9\nday x4\nhour2 x1" || !slices.Equal(a.Fired, want) {
		t.Fatalf("each note its own count (hour: 1 under its count 2): %q %v", a.Context, a.Fired)
	}
	if m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go test ./x"), Session: "no session", Notes: ns}); len(m.Windows) != 0 || len(m.Keys) != 0 {
		t.Fatalf("no session, no counter: nothing to read: %v %v", m.Windows, m.Keys)
	}
	if strings.Contains(Act(ActIn{Hits: m.Hits, Counts: map[string]int64{key: 9}}).Context, "hour2 x9") {
		t.Fatalf("a windowed note never reads the whole total")
	}
}

// A rise past 64 bits holds the count at the largest one, never wraps to 0 (Sonnet review 2026-12-10).
func TestAWindowCountHoldsAtTheEdgeOf64Bits(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	row := func(m int, v int64) store.KV {
		return store.KV{Key: "k", Value: strconv.FormatInt(v, 10), Time: t0.Add(time.Duration(m) * time.Minute)}
	}
	for _, c := range []struct {
		name string
		rows []store.KV
	}{
		{"the rise itself past 64 bits", []store.KV{row(0, math.MinInt64), row(40, math.MaxInt64)}},
		{"the count past 64 bits", []store.KV{row(0, math.MinInt64), row(40, -1), row(50, 5)}},
	} {
		if got := Windowed(c.rows, t0.Add(30*time.Minute), false); got != math.MaxInt64 {
			t.Errorf("%s: %d, want %d", c.name, got, int64(math.MaxInt64))
		}
	}
}

// A cut read (store.KVRowsSince past its limit): the first row is only the value the rest rise from, even when it is
// stamped inside the window.
func TestACutWindowReadRisesFromItsFirstRow(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	rows := []store.KV{{Value: "3", Time: t0.Add(40 * time.Minute)}, {Value: "4", Time: t0.Add(50 * time.Minute)}, {Value: "5", Time: t0.Add(60 * time.Minute)}}
	if got := Windowed(rows, t0, true); got != 2 {
		t.Fatalf("cut: 2 rises over the first row, got %d", got)
	}
	if got := Windowed(rows, t0, false); got != 5 {
		t.Fatalf("not cut: the first row rises from 0, got %d", got)
	}
}
