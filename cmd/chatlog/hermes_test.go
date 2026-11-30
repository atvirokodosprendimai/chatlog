// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/hermes/hermestest"
)

// install --hermes opts in: hermes.json gains the Hermes home, config.json is not touched (an older chatlog refuses a key
// it does not know); ingest --all then reads Hermes's
func TestInstallHermesOptsInAndIngestReadsIt(t *testing.T) {
	h := newHome(t)
	h.write(".config/chatlog/config.json", `{"tei": "http://e:1"}`)
	db := hermestest.New(t, h.path(".hermes/state.db"), "WAL")
	db.Session("s1", "", 1)
	db.Add(hermestest.Msg{Session: "s1", Role: "user", Content: "what does quokkafile hold", Time: 1})
	db.Add(hermestest.Msg{Session: "s1", Role: "assistant", Content: "the deploy keys list", Time: 2})

	if out, err := h.run("", "ingest", "--all"); err != nil || strings.Contains(out, "Hermes") || !strings.Contains(out, "0 files read in") {
		t.Fatalf("off by default: %v\n%s", err, out)
	}
	if out, err := h.run("", "install", "--hermes"); err != nil || !strings.Contains(out, "hermes: reads "+h.path(".hermes")) {
		t.Fatalf("%v\n%s", err, out)
	}
	if cfg := h.read(".config/chatlog/config.json"); cfg != `{"tei": "http://e:1"}` {
		t.Fatalf("config.json changed: %s", cfg)
	}
	if hj := h.read(".config/chatlog/hermes.json"); !strings.Contains(hj, `"homes"`) || !strings.Contains(hj, h.path(".hermes")) {
		t.Fatalf("hermes.json: %s", hj)
	}
	for i := range 2 {
		out, err := h.run("", "ingest", "--all")
		if err != nil || !strings.Contains(out, "1 Hermes files") || !strings.Contains(out, "holds 1 exchanges") {
			t.Fatalf("pass %d: %v\n%s", i, err, out)
		}
	}
	if out, err := h.run("", "export"); err != nil || strings.Count(out, `"uuid":"hermes:`) != 1 || !strings.Contains(out, "quokkafile") {
		t.Fatalf("export: %v\n%s", err, out)
	}
	if out, err := h.run("", "install", "--uninstall", "--hermes"); err != nil || !strings.Contains(out, "no longer reads") {
		t.Fatalf("%v\n%s", err, out)
	}
	if hj := h.read(".config/chatlog/hermes.json"); strings.Contains(hj, ".hermes") {
		t.Fatalf("hermes.json after uninstall: %s", hj)
	}
}
