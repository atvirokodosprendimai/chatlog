// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

func TestDayPrintsTheLogOfOneLocalDay(t *testing.T) {
	dir, st := ownStore(t)
	at := func(day, h, m, s int) time.Time { return time.Date(2026, 11, day, h, m, s, 0, time.UTC) }
	long := strings.Repeat("ė", 200)
	rows := []store.Row{
		{UUID: "r1", Session: "abcdef1234567", Cwd: "/home/u/webshop", Project: "webshop", Time: at(2, 9, 0, 0), End: at(2, 9, 0, 5),
			Words: "fix the build\nplease", Answer: "done",
			Text: "User: fix the build\nplease\n\n[tool Bash 09:00:01Z 2.5s error]\nmake test\n[output error]\nexit 2\n[tool Read 09:00:03Z]\n[output]\nok\n" +
				"[tool Edit 09:00:04Z]\n" + long + "\n[output]\nok\n[assistant]\ndone"},
		{UUID: "r2", Session: "abcdef1234567", Cwd: "/home/u/webshop", Project: "webshop", Time: at(2, 10, 0, 0), End: at(2, 10, 0, 0), Words: "thanks", Text: "User: thanks"},
		{UUID: "r0", Session: "zz", Cwd: "/w/billing", Project: "billing", Time: at(1, 23, 0, 0), End: at(1, 23, 0, 0), Words: "early", Text: "User: early"},
		{UUID: "r4", Session: "zz", Cwd: "/w/billing", Project: "billing", Time: at(2, 22, 30, 0), End: at(2, 22, 30, 0), Words: "late", Text: "User: late"},
		{UUID: "r5", Session: "zz", Cwd: "/w/billing", Project: "billing", Time: at(3, 0, 0, 0), End: at(3, 0, 0, 0), Words: "next day", Text: "User: next day"},
	}
	for i := range rows {
		rows[i].Source, rows[i].Sha = "f", rows[i].UUID
	}
	if err := st.Apply(context.Background(), "f", rows, store.Cursor{}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	r1 := "\n===== 09:00:00Z abcdef12 [webshop] YOU =====\nfix the build\nplease\n" +
		"09:00:01Z abcdef12   tool Bash 09:00:01Z 2.5s error make test\n" +
		"09:00:03Z abcdef12   tool Read 09:00:03Z\n" +
		"09:00:04Z abcdef12   tool Edit 09:00:04Z " + strings.Repeat("ė", 129) + "\n" + // 299 bytes: the line is cut at 300 on a rune boundary
		"----- 09:00:05Z abcdef12 CLAUDE -----\ndone\n" +
		"\n===== 10:00:00Z abcdef12 [webshop] YOU =====\nthanks\n"
	utc := dayCmdWith(func() time.Time { return at(2, 15, 0, 0) })
	if out, err := runOwn(t, dir, utc, "day"); err != nil || out != r1+"\n===== 22:30:00Z zz [billing] YOU =====\nlate\n" {
		t.Fatalf("today, UTC: %v\n%s", err, out)
	}
	eet := dayCmdWith(func() time.Time { return at(5, 15, 0, 0).In(time.FixedZone("EET", 2*3600)) })
	if out, err := runOwn(t, dir, eet, "day", "2026-11-02"); err != nil || out != "\n===== 23:00:00Z zz [billing] YOU =====\nearly\n"+r1 {
		t.Fatalf("a local day is its midnights in UTC: %v\n%s", err, out)
	}
	if out, err := runOwn(t, dir, utc, "day", "2026-11-02", "--project", "billing"); err != nil || out != "\n===== 22:30:00Z zz [billing] YOU =====\nlate\n" {
		t.Fatalf("one project: %v\n%s", err, out)
	}
	if out, err := runOwn(t, dir, utc, "day", "2.11.2026"); err == nil {
		t.Fatalf("a date not YYYY-MM-DD must be refused:\n%s", out)
	}
}
