package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
func TestKVQueueOverTheSocketPushesNotifiesAndRefusesUnknownFields(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rec := &kvq.Recorder{}
	h := Serve(ServeIn{Svc: &search.Service{Store: st}, Notify: rec})
	call := func(body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/kv/queue", strings.NewReader(body)))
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
