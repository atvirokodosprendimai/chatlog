// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package ingest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/hermes/hermestest"
	"github.com/atvirokodosprendimai/chatlog/internal/sqldb"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// hermesSetup is a chatlog store and a fake Hermes home with one session of two exchanges.
func hermesSetup(t *testing.T, journal string) (string, *hermestest.DB, *Ingester) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	home := filepath.Join(dir, "agent")
	h := hermestest.New(t, filepath.Join(home, "state.db"), journal)
	h.Session("s1", "", 1)
	h.Add(hermestest.Msg{Session: "s1", Role: "user", Content: "where is the zanzibar config", Time: 1})
	h.Add(hermestest.Msg{Session: "s1", Role: "assistant", Content: "in etc/zanzibar.yml", Time: 2})
	h.Add(hermestest.Msg{Session: "s1", Role: "user", Content: "and its owner", Time: 3})
	h.Add(hermestest.Msg{Session: "s1", Role: "assistant", Content: "the ops team", Time: 4})
	return dir, h, &Ingester{Store: st, Hermes: []string{home}, Limit: 4000}
}

type hrow struct {
	uuid, project, answer, source string
	closed                        bool
}

func hermesRows(t *testing.T, dir string) []hrow {
	t.Helper()
	db, err := sqldb.Open(sqldb.OpenIn{Path: filepath.Join(dir, "c.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rs, err := db.Query(`SELECT uuid, project, answer, source, closed FROM exchanges WHERE uuid LIKE 'hermes:%' ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	var out []hrow
	for rs.Next() {
		var r hrow
		if err := rs.Scan(&r.uuid, &r.project, &r.answer, &r.source, &r.closed); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestHermesIngestTwiceStoresEachExchangeOnce(t *testing.T) {
	dir, _, in := hermesSetup(t, "WAL")
	for range 2 {
		if err := in.Scan(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	got := hermesRows(t, dir)
	if len(got) != 2 || got[0].answer != "in etc/zanzibar.yml" || !got[0].closed || got[1].answer != "the ops team" || got[1].closed {
		t.Fatalf("%+v", got)
	}
	// no cwd: the profile's project, the one its notes are under; the source names the file and the session
	if got[0].project != "agent-fleet" || !strings.HasPrefix(got[0].source, "hermes:") || !strings.HasSuffix(got[0].source, "state.db#s1") {
		t.Fatalf("%+v", got[0])
	}
}

func TestHermesANewMessageIsOneNewExchangeAndClosesTheOpenOne(t *testing.T) {
	dir, h, in := hermesSetup(t, "WAL")
	ctx := context.Background()
	if err := in.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	h.Add(hermestest.Msg{Session: "s1", Role: "assistant", Content: "the ops team, since May", Time: 5})
	h.Add(hermestest.Msg{Session: "s1", Role: "user", Content: "thanks", Time: 6})
	if err := in.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	got := hermesRows(t, dir)
	if len(got) != 3 || got[1].answer != "the ops team, since May" || !got[1].closed || got[2].closed {
		t.Fatalf("%+v", got)
	}
}

func TestHermesReadsInBatchesUntilTheFileIsRead(t *testing.T) {
	dir, _, in := hermesSetup(t, "WAL")
	in.HermesBatch = 3 // a full batch of three ids, then a short one of the fourth
	if err := in.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := hermesRows(t, dir); len(got) != 2 || got[1].answer != "the ops team" {
		t.Fatalf("%+v", got)
	}
	if c, err := in.Store.CursorOf(context.Background(), HermesCursor(in.HermesDBs()[0].Path)); err != nil || c.ReadTo != 4 {
		t.Fatalf("file cursor %+v %v", c, err)
	}
}

func TestHermesASessionWithACwdIsFiledUnderItsDirectory(t *testing.T) {
	dir, h, in := hermesSetup(t, "WAL")
	work := filepath.Join(dir, "webshop")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	h.Session("s2", work, 5)
	h.Add(hermestest.Msg{Session: "s2", Role: "user", Content: "fix the cart", Time: 5})
	if err := in.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := hermesRows(t, dir); len(got) != 3 || got[2].project != "webshop" {
		t.Fatalf("%+v", got)
	}
}

func TestHermesBusyFileIsSkippedAndReadAtTheNextPass(t *testing.T) {
	dir, h, in := hermesSetup(t, "DELETE") // a rollback journal: Hermes's exclusive lock keeps readers out
	in.HermesBusy = -1                     // no wait: the test must not sleep on a real clock
	ctx := context.Background()
	conn, err := h.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	err = in.Scan(ctx)
	if err == nil || !strings.Contains(err.Error(), "retried next pass") {
		t.Fatalf("a locked file: %v", err)
	}
	if got := hermesRows(t, dir); len(got) != 0 {
		t.Fatalf("read through a lock: %+v", got)
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if err := in.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if got := hermesRows(t, dir); len(got) != 2 {
		t.Fatalf("after the lock: %+v", got)
	}
}
