package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The socket's /kv/queue runs an op on the server's one store and sends the push event through the Notify it was given;
// an unknown field is refused at once (a misspelt force must never archive as its default). No listener: ServeHTTP is called.
func TestKVQueueRouteServesPushNotifiesAndRefusesUnknownFields(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rec := &kvq.Recorder{}
	h := Serve(ServeIn{Svc: &search.Service{Store: st}, Notify: rec})
	call := func(body string) (int, string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/kv/queue", strings.NewReader(body))
		req.Header.Set(OwnProjectHeader, "p") // the made-up project p is the caller's own
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	code, body := call(`{"op":"push","project":"p","prefix":"agent/x","item":"step 1"}`)
	var a kvq.Answer
	if code != 200 || json.Unmarshal([]byte(body), &a) != nil || a.Seq != 1 || a.Key != "agent/x/000001" {
		t.Fatalf("push: %d %s", code, body)
	}
	if ev := rec.Events(); len(ev) != 1 || ev[0].Prefix != "agent/x" || ev[0].Project != "p" {
		t.Fatalf("one event through the server's Notify: %+v", ev)
	}
	if code, body = call(`{"op":"archive","project":"p","prefix":"agent/x","forse":true}`); code != 400 || !strings.Contains(body, "forse") {
		t.Fatalf("an unknown field is refused: %d %s", code, body)
	}
	if code, body = call(`{"op":"archive","project":"p","prefix":"agent/x"}`); code != 400 || !strings.Contains(body, "not done") {
		t.Fatalf("a refusal is 400: %d %s", code, body)
	}
	if kv, _ := st.KVRead(t.Context(), "p", []string{"agent/x/000001"}, nil, time.Time{}); len(kv) != 1 {
		t.Fatalf("the item is still live: %+v", kv)
	}
}

// A push names its project by an alias or by the key; the event names it by the key either way, and carries the item,
// so a reader of the events file (the MCP channel) keeps to its own project without asking the store.
func TestKVQueuePushEventNamesTheResolvedProjectAndTheItem(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	key := "095355b8d219c6c26bdf0cc098e488ab46578dc8"
	if err := st.AddAlias(t.Context(), key, "teis"); err != nil {
		t.Fatal(err)
	}
	rec := &kvq.Recorder{}
	h := Serve(ServeIn{Svc: &search.Service{Store: st}, Notify: rec})
	for _, project := range []string{"teis", key} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/kv/queue", strings.NewReader(`{"op":"push","project":"`+project+`","prefix":"agent/x","item":"done x"}`)))
		if w.Code != 200 {
			t.Fatalf("push as %s: %d %s", project, w.Code, w.Body)
		}
	}
	ev := rec.Events()
	if len(ev) != 2 || ev[0].Project != key || ev[1].Project != key || ev[0].Item != "done x" || ev[1].Seq != 2 {
		t.Fatalf("both events name the key and carry the item: %+v", ev)
	}
}

// GET /project answers the key an alias stands for, the key the push events name; an empty name is refused.
func TestProjectRouteResolvesAnAliasToTheKey(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	key := "095355b8d219c6c26bdf0cc098e488ab46578dc8"
	if err := st.AddAlias(t.Context(), key, "teis"); err != nil {
		t.Fatal(err)
	}
	h := Serve(ServeIn{Svc: &search.Service{Store: st}})
	for name, want := range map[string]string{"teis": key, key: key, "[095355b]": key} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/project?name="+url.QueryEscape(name), nil))
		var out ProjectOut
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Key != want {
			t.Errorf("%s: %d %s, want key %s", name, w.Code, w.Body, want)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/project?name=", nil))
	if w.Code == 200 {
		t.Errorf("an empty name is refused: %d %s", w.Code, w.Body)
	}
}
