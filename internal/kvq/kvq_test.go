package kvq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// fakeClock is time as an argument: it moves only when the test says.
type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time          { return c.t }
func (c *fakeClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

type rig struct {
	ctx   context.Context
	path  string
	st    *store.Store
	clock *fakeClock
	rec   *Recorder
	q     *Queue
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{ctx: store.WithOwn(context.Background(), "p"), path: filepath.Join(t.TempDir(), "chatlog.db"), // "p": the tests' own project
		clock: &fakeClock{t: time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)}, rec: &Recorder{}}
	r.open(t)
	return r
}

// open (re)opens the store file and makes a fresh queue on it, as a server restart does.
func (r *rig) open(t *testing.T) {
	t.Helper()
	st, err := store.Open(r.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r.st = st
	r.q = &Queue{Store: st, Now: r.clock.Now, Notify: r.rec}
}

func (r *rig) do(t *testing.T, req Request) Answer {
	t.Helper()
	if req.Project == "" {
		req.Project = "p"
	}
	a, err := r.q.Do(r.ctx, req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Op, req.Prefix, err)
	}
	return a
}

func (r *rig) refused(t *testing.T, req Request, want string) {
	t.Helper()
	if req.Project == "" {
		req.Project = "p"
	}
	_, err := r.q.Do(r.ctx, req)
	if !errors.Is(err, store.ErrRefused) || !strings.Contains(err.Error(), want) {
		t.Fatalf("%s %s: want a refusal naming %q, got %v", req.Op, req.Prefix, want, err)
	}
}

func (r *rig) push(t *testing.T, prefix string, items ...string) {
	t.Helper()
	for _, it := range items {
		r.do(t, Request{Op: "push", Prefix: prefix, Item: it})
	}
}

func (r *rig) heads(t *testing.T, prefix string) map[string]string {
	t.Helper()
	kv, err := r.st.KVRead(r.ctx, "p", nil, []string{prefix}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range kv {
		out[e.Key] = e.Value
	}
	return out
}

func TestClaimFIFOTakesTheOldestOpenItem(t *testing.T) {
	r := newRig(t)
	r.push(t, "jobs", "a", "b", "c")
	a := r.do(t, Request{Op: "claim", Prefix: "jobs", Who: "w1"})
	if a.Seq != 1 || a.Item.Item != "a" || a.Key != "jobs/000001" {
		t.Fatalf("fifo takes seq 1 (a): %+v", a)
	}
	if a = r.do(t, Request{Op: "claim", Prefix: "jobs", Who: "w1", Order: FIFO}); a.Seq != 2 {
		t.Fatalf("the next fifo claim takes seq 2: %+v", a)
	}
}

func TestClaimLIFOTakesTheNewestOpenItem(t *testing.T) {
	r := newRig(t)
	r.push(t, "stack", "a", "b", "c")
	if a := r.do(t, Request{Op: "claim", Prefix: "stack", Who: "w", Order: LIFO}); a.Seq != 3 || a.Item.Item != "c" {
		t.Fatalf("lifo takes seq 3 (c): %+v", a)
	}
	if a := r.do(t, Request{Op: "claim", Prefix: "stack", Who: "w", Order: LIFO}); a.Seq != 2 {
		t.Fatalf("the next lifo claim takes seq 2: %+v", a)
	}
	r.refused(t, Request{Op: "claim", Prefix: "stack", Who: "w", Order: "random"}, "fifo or lifo")
}

// Two claimers race for the same item: claimer A reads, and before A writes, claimer B takes the item. A's conditional
// write is refused, so A reads again and takes the next one. No clock, no goroutine: the race is put between A's read and write.
func TestTwoClaimsRacingForOneItemGetDifferentItems(t *testing.T) {
	r := newRig(t)
	r.push(t, "jobs", "a", "b")
	rival := &Queue{Store: r.st, Now: r.clock.Now}
	var b Answer
	ran := false
	r.q.beforeWrite = func() {
		if ran {
			return
		}
		ran = true
		var err error
		if b, err = rival.Do(r.ctx, Request{Op: "claim", Project: "p", Prefix: "jobs", Who: "B"}); err != nil {
			t.Fatal(err)
		}
	}
	a := r.do(t, Request{Op: "claim", Prefix: "jobs", Who: "A"})
	if !ran || b.Seq != 1 || a.Seq != 2 {
		t.Fatalf("B took seq 1 inside A's race, so A must get seq 2: A %d, B %d", a.Seq, b.Seq)
	}
	h := r.heads(t, "jobs/")
	if !strings.Contains(h["jobs/000001"], "by=B") || !strings.Contains(h["jobs/000002"], "by=A") {
		t.Fatalf("each item names its own claimer: %v", h)
	}
}

func TestPushRacingForOneSeqTakesTheNext(t *testing.T) {
	r := newRig(t)
	rival := &Queue{Store: r.st, Now: r.clock.Now}
	ran := false
	r.q.beforeWrite = func() {
		if !ran {
			ran = true
			if _, err := rival.Do(r.ctx, Request{Op: "push", Project: "p", Prefix: "jobs", Item: "rival"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if a := r.do(t, Request{Op: "push", Prefix: "jobs", Item: "mine"}); a.Seq != 2 {
		t.Fatalf("the rival took seq 1, so this push gets 2: %+v", a)
	}
	if h := r.heads(t, "jobs/"); h["jobs/000001"] != "[ ] rival" || h["jobs/000002"] != "[ ] mine" {
		t.Fatalf("both items kept: %v", h)
	}
}

func TestDoneKeepsTheKeyAndItsBody(t *testing.T) {
	r := newRig(t)
	r.do(t, Request{Op: "push", Prefix: "jobs", Item: "a", Body: "the long text"})
	r.do(t, Request{Op: "claim", Prefix: "jobs", Who: "w"})
	r.clock.Advance(time.Minute)
	d := r.do(t, Request{Op: "done", Prefix: "jobs", Seq: 1, Note: "ok sha 123"})
	want := "[x] a | done by=w at=2026-12-06T04:01:00Z note=ok sha 123"
	if d.Item.Head != want || d.Item.State != StateDone || d.Item.Who != "w" {
		t.Fatalf("done head: %+v", d.Item)
	}
	kv, err := r.st.KVReadFull(r.ctx, "p", []string{"jobs/000001"}, nil, time.Time{}, false, true)
	if err != nil || len(kv) != 1 || kv[0].Value != want || kv[0].Body != "the long text" {
		t.Fatalf("the key stays live with the done head and its body: %+v %v", kv, err)
	}
	r.refused(t, Request{Op: "done", Prefix: "jobs", Seq: 1}, "is done")
}

func TestReleasePutsAClaimBackToOpen(t *testing.T) {
	r := newRig(t)
	r.push(t, "jobs", "a")
	r.do(t, Request{Op: "claim", Prefix: "jobs", Who: "w"})
	if a := r.do(t, Request{Op: "release", Prefix: "jobs", Seq: 1}); a.Item.Head != "[ ] a" {
		t.Fatalf("released head: %+v", a.Item)
	}
	if a := r.do(t, Request{Op: "claim", Prefix: "jobs", Who: "w2"}); a.Seq != 1 {
		t.Fatalf("the released item is open again: %+v", a)
	}
	r.do(t, Request{Op: "done", Prefix: "jobs", Seq: 1})
	r.refused(t, Request{Op: "release", Prefix: "jobs", Seq: 1}, "takes an item that is claimed")
}

func TestLsCountsEachStateAndTheProgress(t *testing.T) {
	r := newRig(t)
	r.push(t, "jobs", "a", "b", "c", "d")
	r.do(t, Request{Op: "claim", Prefix: "jobs", Who: "w"})
	r.do(t, Request{Op: "claim", Prefix: "jobs", Who: "w"})
	r.do(t, Request{Op: "done", Prefix: "jobs", Seq: 1})
	if a := r.do(t, Request{Op: "claim", Prefix: "empty", Who: "w"}); !a.Empty {
		t.Fatalf("no open item: empty, not an error: %+v", a)
	}
	a := r.do(t, Request{Op: "ls", Prefix: "jobs/"})
	c := a.Counts
	if c.Open != 2 || c.Claimed != 1 || c.Done != 1 || c.Total != 4 || c.Progress != "1/4" || a.Archived || len(a.Items) != 4 {
		t.Fatalf("ls: %+v %+v", c, a)
	}
	for i, it := range a.Items {
		if it.Seq != i+1 {
			t.Fatalf("items in seq order: %+v", a.Items)
		}
	}
}

func TestTwoCursorsEachSeeEveryItem(t *testing.T) {
	r := newRig(t)
	r.push(t, "ev", "a", "b", "c")
	for _, c := range []string{"one", "two"} {
		a := r.do(t, Request{Op: "read", Prefix: "ev", Cursor: c})
		if len(a.Items) != 3 || a.Items[0].Item != "a" || a.Items[2].Item != "c" {
			t.Fatalf("cursor %s sees every item: %+v", c, a.Items)
		}
	}
	r.do(t, Request{Op: "claim", Prefix: "ev", Who: "w"}) // a claim takes from the queue; a subscriber still sees the item
	if a := r.do(t, Request{Op: "read", Prefix: "ev", Cursor: "two", Limit: 2}); len(a.Items) != 2 || a.Items[0].State != StateClaimed {
		t.Fatalf("limit 2, any state: %+v", a.Items)
	}
}

func TestAckMovesOnlyItsOwnCursor(t *testing.T) {
	r := newRig(t)
	r.push(t, "ev", "a", "b", "c")
	if a := r.do(t, Request{Op: "ack", Prefix: "ev", Cursor: "one", Seq: 2}); a.CursorSeq != 2 || a.Key != "ev/cursor-one" {
		t.Fatalf("ack: %+v", a)
	}
	if a := r.do(t, Request{Op: "read", Prefix: "ev", Cursor: "one"}); len(a.Items) != 1 || a.Items[0].Seq != 3 || a.CursorSeq != 2 {
		t.Fatalf("cursor one reads after 2: %+v", a)
	}
	if a := r.do(t, Request{Op: "read", Prefix: "ev", Cursor: "two"}); len(a.Items) != 3 || a.CursorSeq != 0 {
		t.Fatalf("cursor two did not move: %+v", a)
	}
	r.refused(t, Request{Op: "ack", Prefix: "ev", Cursor: "one", Seq: 1}, "move it back")
	r.refused(t, Request{Op: "ack", Prefix: "ev", Cursor: "one", Seq: 9}, "no live item seq 9")
	if a := r.do(t, Request{Op: "ls", Prefix: "ev"}); a.Counts.Total != 3 {
		t.Fatalf("a cursor is not an item: %+v", a.Counts)
	}
}

func TestPushEmitsExactlyOneEvent(t *testing.T) {
	r := newRig(t)
	r.push(t, "ev", "a")
	r.refused(t, Request{Op: "push", Prefix: "ev", Item: "bad | item"}, "separates")
	r.do(t, Request{Op: "claim", Prefix: "ev", Who: "w"})
	got := r.rec.Events()
	want := Event{Project: "p", Prefix: "ev", Seq: 1, Key: "ev/000001", Item: "a", At: r.clock.t}
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("one push, one event (a refused push and a claim send none): %+v", got)
	}
}

func TestAFailedNotifyKeepsThePushAndWarns(t *testing.T) {
	r := newRig(t)
	if _, err := r.st.KVWrite(r.ctx, "p", map[string]string{"seed": "x"}, nil); err != nil { // "p" exists first: its creating write warns
		t.Fatal(err)
	}
	r.rec.Err = errors.New("port down")
	if a := r.do(t, Request{Op: "push", Prefix: "ev", Item: "b"}); a.Seq != 1 || len(a.Warnings) != 1 || !strings.Contains(a.Warnings[0], "port down") {
		t.Fatalf("a failed notify keeps the push and warns: %+v", a)
	}
	if h := r.heads(t, "ev/"); h["ev/000001"] != "[ ] b" {
		t.Fatalf("the item is stored: %v", h)
	}
}

func TestFileNotifierAppendsOneLinePerEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), EventsFile)
	f := &FileNotifier{Path: path}
	at := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	for seq := 1; seq <= 2; seq++ {
		if err := f.Notify(Event{Project: "p", Prefix: "ev", Seq: seq, Key: fmt.Sprintf("ev/%06d", seq), At: at}); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("two events, two lines: %q", raw)
	}
	var e Event
	if err := json.Unmarshal([]byte(lines[1]), &e); err != nil || e.Seq != 2 || e.Key != "ev/000002" || !e.At.Equal(at) {
		t.Fatalf("a line reads back as its event: %+v %v", e, err)
	}
}

func TestAnOpGivesUpAfterLosingTheRaceTriesTimes(t *testing.T) {
	r := newRig(t)
	rivals := 0
	r.q.beforeWrite = func() { // a rival takes the seq this push read, every time
		rivals++
		if _, err := r.st.KVWrite(r.ctx, "p", map[string]string{fmt.Sprintf("race/%06d", rivals): "[ ] rival"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	r.refused(t, Request{Op: "push", Prefix: "race", Item: "mine"}, "lost the race 8 times")
	if rivals != Tries {
		t.Fatalf("it read again %d times, want %d", rivals, Tries)
	}
}

func TestAGlobalListAndAProjectListOfOneNameAreTwoLists(t *testing.T) {
	r := newRig(t)
	r.push(t, "global/jobs", "g1", "g2")
	if a := r.do(t, Request{Op: "push", Prefix: "jobs", Item: "p1"}); a.Seq != 1 {
		t.Fatalf("the project list does not count the global one's seqs: %+v", a)
	}
	if a := r.do(t, Request{Op: "ls", Prefix: "jobs"}); a.Counts.Total != 1 || a.Items[0].Item != "p1" {
		t.Fatalf("ls of the project list shows only its items: %+v", a)
	}
	if a := r.do(t, Request{Op: "ls", Prefix: "global/jobs"}); a.Counts.Total != 2 {
		t.Fatalf("ls of the global list shows only its items: %+v", a)
	}
}

func TestSeqContinuesAfterARestartAndAnArchive(t *testing.T) {
	r := newRig(t)
	r.push(t, "jobs", "a", "b")
	r.open(t) // a restart: new store handle, new queue
	if a := r.do(t, Request{Op: "push", Prefix: "jobs", Item: "c"}); a.Seq != 3 {
		t.Fatalf("seq continues after a restart: %+v", a)
	}
	r.do(t, Request{Op: "archive", Prefix: "jobs", Force: true})
	if a := r.do(t, Request{Op: "push", Prefix: "jobs", Item: "d"}); a.Seq != 4 {
		t.Fatalf("a seq is never reused, archived ones count: %+v", a)
	}
}

func TestAnOldShapePrefixStillReadsWithKVRead(t *testing.T) {
	r := newRig(t)
	old := map[string]string{"todo/x/00": "agent x next=step 2", "todo/x/01": "[x] step 1", "todo/x/02": "[ ] step 2"}
	if _, err := r.st.KVWrite(r.ctx, "p", old, nil); err != nil {
		t.Fatal(err)
	}
	r.push(t, "todo/y", "new")
	if got := r.heads(t, "todo/x/"); fmt.Sprint(got) != fmt.Sprint(old) {
		t.Fatalf("kv_read reads the old notes unchanged: %v", got)
	}
	a := r.do(t, Request{Op: "ls", Prefix: "todo/x"})
	if c := a.Counts; c.Done != 1 || c.Open != 1 || c.Other != 0 || c.Progress != "1/2" {
		t.Fatalf("ls reads an old todo list: the 00 head is no item (seqs start at 1), [x] done, [ ] open: %+v", c)
	}
}

// An agent's progress is a fifo task list under agent/<name>: the plan steps are pushed, each is claimed when started
// and done when finished, and ls gives k/N.
func TestAgentProgressIsAFifoTaskList(t *testing.T) {
	r := newRig(t)
	steps := []string{"read kv.go", "write words", "write code"}
	r.push(t, "agent/chatq", steps...)
	for k, s := range steps {
		c := r.do(t, Request{Op: "claim", Prefix: "agent/chatq", Who: "chatq"})
		if c.Item.Item != s {
			t.Fatalf("step %d starts in plan order: %+v", k+1, c.Item)
		}
		r.do(t, Request{Op: "done", Prefix: "agent/chatq", Seq: c.Seq})
		if p := r.do(t, Request{Op: "ls", Prefix: "agent/chatq"}).Counts.Progress; p != fmt.Sprintf("%d/3", k+1) {
			t.Fatalf("after step %d: progress %s", k+1, p)
		}
	}
}

func TestArchiveIsRefusedWhileAnItemIsOpen(t *testing.T) {
	r := newRig(t)
	r.push(t, "agent/x", "a", "b")
	r.do(t, Request{Op: "claim", Prefix: "agent/x", Who: "x"})
	r.refused(t, Request{Op: "archive", Prefix: "agent/x"}, "not done (1 claimed, 2 open)")
	if a := r.do(t, Request{Op: "ls", Prefix: "agent/x"}); a.Archived || a.Counts.Total != 2 {
		t.Fatalf("a refused archive deletes nothing: %+v", a)
	}
	if a := r.do(t, Request{Op: "archive", Prefix: "agent/x", Force: true}); a.Deleted != 2 {
		t.Fatalf("force archives an unfinished list: %+v", a)
	}
}

func TestArchiveIsRefusedWhileACursorIsBehind(t *testing.T) {
	r := newRig(t)
	r.push(t, "agent/x", "a", "b")
	r.do(t, Request{Op: "ack", Prefix: "agent/x", Cursor: "cockpit", Seq: 1})
	r.do(t, Request{Op: "done", Prefix: "agent/x", Seq: 1})
	r.do(t, Request{Op: "done", Prefix: "agent/x", Seq: 2})
	r.refused(t, Request{Op: "archive", Prefix: "agent/x"}, "cursor cockpit behind")
	r.do(t, Request{Op: "ack", Prefix: "agent/x", Cursor: "cockpit", Seq: 2})
	if a := r.do(t, Request{Op: "archive", Prefix: "agent/x"}); a.Deleted != 3 {
		t.Fatalf("once the cursor has read everything, the list archives: %+v", a)
	}
}

func TestArchiveAfterAllDoneIsReadableWithDeleted(t *testing.T) {
	r := newRig(t)
	r.push(t, "agent/x", "a", "b")
	r.do(t, Request{Op: "ack", Prefix: "agent/x", Cursor: "cockpit", Seq: 2})
	r.do(t, Request{Op: "done", Prefix: "agent/x", Seq: 1})
	r.do(t, Request{Op: "done", Prefix: "agent/x", Seq: 2})
	if a := r.do(t, Request{Op: "archive", Prefix: "agent/x"}); a.Deleted != 3 || !a.Archived {
		t.Fatalf("archive deletes both items and the cursor: %+v", a)
	}
	if h := r.heads(t, "agent/x/"); len(h) != 0 {
		t.Fatalf("nothing live after the archive: %v", h)
	}
	kv, err := r.st.KVReadFull(r.ctx, "p", nil, []string{"agent/x/"}, time.Time{}, true, false)
	if err != nil || len(kv) != 3 || kv[0].DeletedAt == nil || kv[0].Value != "[x] a | done at=2026-12-06T04:00:00Z" {
		t.Fatalf("with_deleted reads the archived list as it stood: %+v %v", kv, err)
	}
	a := r.do(t, Request{Op: "ls", Prefix: "agent/x"})
	if !a.Archived || a.Counts.Progress != "2/2" || len(a.Items) != 2 || !a.Items[0].Deleted {
		t.Fatalf("ls of an archived list says so: %+v", a)
	}
	r.refused(t, Request{Op: "archive", Prefix: "agent/x"}, "nothing live")
}

func TestHeadsParseBack(t *testing.T) {
	for _, it := range []Item{
		{State: StateOpen, Item: "a | b c"},
		{State: StateClaimed, Item: "x", Who: "w", At: "T"},
		{State: StateDone, Item: "x", Who: "w", At: "T", Note: "n with spaces"},
		{State: StateDone, Item: "x", At: "T"},
	} {
		got := parseHead(head(it))
		got.Head = ""
		if got != it {
			t.Errorf("%q parses to %+v, want %+v", head(it), got, it)
		}
	}
}

func TestBadRequestsAreRefused(t *testing.T) {
	r := newRig(t)
	for _, c := range []struct {
		req  Request
		want string
	}{
		{Request{Op: "pop", Prefix: "q"}, `op "pop"`},
		{Request{Op: "ls", Prefix: ""}, "prefix: name one"},
		{Request{Op: "ls", Prefix: "a/b/c/d/e"}, "at most 4 segments"},
		{Request{Op: "ls", Prefix: "global"}, "prefix: name one"},
		{Request{Op: "push", Prefix: "q", Item: strings.Repeat("x", ItemMax+1)}, "item:"},
		{Request{Op: "done", Prefix: "q", Seq: 1, Note: strings.Repeat("n", NoteMax+1)}, "note:"},
		{Request{Op: "push", Prefix: "q"}, "item: required"},
		{Request{Op: "claim", Prefix: "q"}, "who: required"},
		{Request{Op: "claim", Prefix: "q", Who: "two words"}, "one word"},
		{Request{Op: "done", Prefix: "q"}, "seq:"},
		{Request{Op: "read", Prefix: "q", Cursor: "a/b"}, "letters, digits"},
	} {
		r.refused(t, c.req, c.want)
	}
}
