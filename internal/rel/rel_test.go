// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package rel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

// fakeClock is the Timer port of a test: it records each d asked and fires only when the test sends on c.
type fakeClock struct {
	mu      sync.Mutex
	ds      []time.Duration
	c       chan time.Time
	stopped int
}

func newClock() *fakeClock { return &fakeClock{c: make(chan time.Time, 1)} }

func (f *fakeClock) timer(d time.Duration) (<-chan time.Time, func() bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ds = append(f.ds, d)
	return f.c, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.stopped++
		return true
	}
}

func near(keys ...string) []Note {
	var ns []Note
	for i, k := range keys {
		ns = append(ns, Note{Key: k, Value: "v " + k, Score: 0.9 - float64(i)/10})
	}
	return ns
}

func TestJudgeLabels(t *testing.T) {
	for _, l := range Labels {
		t.Run(l, func(t *testing.T) {
			clk := newClock()
			f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) { return l, nil }}
			out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a", "rule/b"),
				Classifier: f, Timer: clk.timer})
			if out.By != ByClassifier || out.Why != "" || len(out.Rel) != 2 {
				t.Fatalf("out = %+v, want 2 rows by classifier, no why", out)
			}
			for i, j := range out.Rel {
				if j.Label != l || j.Key != []string{"rule/a", "rule/b"}[i] {
					t.Fatalf("row %d = %+v, want label %q", i, j, l)
				}
			}
			if clk.stopped == 0 {
				t.Fatalf("timer never stopped")
			}
		})
	}
}

func TestJudgeTimeoutIsNear(t *testing.T) {
	clk := newClock()
	clk.c <- time.Time{} // the bound has passed: the test fires the timer
	var cancelled atomic.Int32
	f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) {
		<-ctx.Done() // answers only after Judge cancelled its ctx
		cancelled.Add(1)
		return Supersedes, ctx.Err()
	}}
	out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a", "rule/b", "rule/c"),
		Classifier: f, Timer: clk.timer})
	if out.By != ByNear || out.Why != whyBound+"1s" {
		t.Fatalf("out = %+v, want by near, why %q", out, whyBound+"1s")
	}
	for _, j := range out.Rel {
		if j.Label != Near {
			t.Fatalf("row %+v, want near", j)
		}
	}
	if !reflect.DeepEqual(clk.ds, []time.Duration{Budget}) {
		t.Fatalf("timer got %v, want [Budget]", clk.ds)
	}
	if clk.stopped == 0 {
		t.Fatalf("timer never stopped")
	}
}

func TestJudgeCtxDoneIsNear(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the caller's bound (embed + classify) is already spent
	f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) {
		<-ctx.Done()
		return Supersedes, nil // a label that comes too late is ignored
	}}
	out := Judge(ctx, JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a", "rule/b"), Classifier: f,
		Timer: newClock().timer})
	if out.By != ByNear || out.Why != whyCtx+context.Canceled.Error() || len(out.Rel) != 2 {
		t.Fatalf("out = %+v, want 2 near rows by near, why %q", out, whyCtx+context.Canceled.Error())
	}
	for _, j := range out.Rel {
		if j.Label != Near {
			t.Fatalf("row %+v, want near", j)
		}
	}
}

func TestJudgeGarbageIsNear(t *testing.T) {
	for _, c := range []struct {
		name, answer string
		err          error
		why          string
	}{
		{"punct", "Supersedes!!", nil, `"Supersedes!!"`},
		{"empty", "", nil, `""`},
		{"word", "maybe", nil, `"maybe"`},
		{"error", "", errors.New("connection refused"), "connection refused"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) { return c.answer, c.err }}
			out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a"),
				Classifier: f, Timer: newClock().timer})
			if out.By != ByNear || len(out.Rel) != 1 || out.Rel[0].Label != Near || !strings.Contains(out.Why, c.why) {
				t.Fatalf("out = %+v, want near, why containing %s", out, c.why)
			}
		})
	}
}

func TestJudgeNoClassifier(t *testing.T) {
	clk := newClock()
	out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a", "rule/b"), Timer: clk.timer})
	if out.By != ByNear || out.Why != "no classifier" || len(out.Rel) != 2 {
		t.Fatalf("out = %+v, want 2 near rows, why no classifier", out)
	}
	for _, j := range out.Rel {
		if j.Label != Near {
			t.Fatalf("row %+v, want near", j)
		}
	}
}

func TestJudgeTakesNearMax(t *testing.T) {
	var calls atomic.Int32
	f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) {
		calls.Add(1)
		return SeeAlso, nil
	}}
	out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("a", "b", "c", "d", "e"),
		Classifier: f, Timer: newClock().timer})
	var keys []string
	for _, j := range out.Rel {
		keys = append(keys, j.Key)
	}
	if !reflect.DeepEqual(keys, []string{"a", "b", "c"}) || calls.Load() != 3 {
		t.Fatalf("judged %v with %d calls, want [a b c] and 3", keys, calls.Load())
	}
}

const realAnswer = `{"id":"chatcmpl-1","object":"chat.completion","model":"qwen3-0.6b",` +
	`"choices":[{"index":0,"message":{"role":"assistant","content":" same\n"},"finish_reason":"stop"}],` +
	`"usage":{"prompt_tokens":200,"completion_tokens":2}}`

func TestParse(t *testing.T) {
	if l, err := Parse([]byte(realAnswer)); err != nil || l != Same {
		t.Fatalf("Parse(real) = %q, %v; want same", l, err)
	}
	long := strings.Repeat("x", 200)
	garbage := `{"choices":[{"message":{"content":"Supersedes!! ` + long + `"}}]}`
	if _, err := Parse([]byte(garbage)); err == nil || !strings.Contains(err.Error(), "Supersedes!!") ||
		strings.Contains(err.Error(), long[:100]) {
		t.Fatalf("Parse(garbage) err = %v, want one naming the content cut to 80 bytes", err)
	}
	if _, err := Parse([]byte(`{"choices":[]}`)); err == nil {
		t.Fatalf("Parse(no choices) gave no error")
	}
	if _, err := Parse([]byte(`not json`)); err == nil {
		t.Fatalf("Parse(bad json) gave no error")
	}
}

type wireBody struct {
	Model              string   `json:"model"`
	Temperature        *float64 `json:"temperature"`
	MaxTokens          int      `json:"max_tokens"`
	ChatTemplateKwargs struct {
		EnableThinking *bool `json:"enable_thinking"`
	} `json:"chat_template_kwargs"`
	StructuredOutputs struct {
		Choice []string `json:"choice"`
	} `json:"structured_outputs"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

func checkWire(t *testing.T, raw []byte, model string) wireBody {
	t.Helper()
	var w wireBody
	if err := json.Unmarshal(raw, &w); err != nil {
		t.Fatalf("body does not decode: %v", err)
	}
	if w.Model != model || w.Temperature == nil || *w.Temperature != 0 || w.MaxTokens != 8 ||
		w.ChatTemplateKwargs.EnableThinking == nil || *w.ChatTemplateKwargs.EnableThinking ||
		!reflect.DeepEqual(w.StructuredOutputs.Choice, Labels) {
		t.Fatalf("body = %s", raw)
	}
	if len(w.Messages) != 2 || w.Messages[0].Role != "system" || w.Messages[1].Role != "user" {
		t.Fatalf("messages = %+v, want system then user", w.Messages)
	}
	return w
}

func TestBody(t *testing.T) {
	in := ClassifyIn{New: Note{Key: "rule/b", Value: "use B"}, Old: Note{Key: "rule/a", Value: "use A"}}
	raw, err := Body("qwen3-0.6b", in)
	if err != nil {
		t.Fatal(err)
	}
	w := checkWire(t, raw, "qwen3-0.6b")
	for _, l := range Labels {
		if !strings.Contains(w.Messages[0].Content, l) {
			t.Fatalf("system line does not define %q: %s", l, w.Messages[0].Content)
		}
	}
	if got, want := w.Messages[1].Content, "OLD: rule/a: use A\nNEW: rule/b: use B\nLabel:"; got != want {
		t.Fatalf("user line = %q, want %q", got, want)
	}

	long := strings.Repeat("€", 200) // 3 bytes a rune: 400 bytes falls inside a rune
	raw, err = Body("m", ClassifyIn{New: Note{Key: "k", Value: long}, Old: Note{Key: "o", Value: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	w = checkWire(t, raw, "m")
	v := strings.TrimSuffix(strings.TrimPrefix(w.Messages[1].Content, "OLD: o: x\nNEW: k: "), "\nLabel:")
	if len(v) != 399 || !utf8.ValidString(v) {
		t.Fatalf("cut value is %d bytes (valid %v), want 399 valid", len(v), utf8.ValidString(v))
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{},
		Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

func TestHTTPClassify(t *testing.T) {
	in := ClassifyIn{New: Note{Key: "rule/b", Value: "use B"}, Old: Note{Key: "rule/a", Value: "use A"}}
	content := func(c string) string {
		return `{"choices":[{"message":{"role":"assistant","content":"` + c + `"}}]}`
	}
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   string
		bad    bool
	}{
		{"label", 200, content("supersedes"), Supersedes, false},
		{"status", 500, "boom", "", true},
		{"garbage", 200, content("Supersedes!!"), "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var seen bool
			rt := roundTrip(func(r *http.Request) (*http.Response, error) {
				seen = true
				if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" ||
					r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("request %s %s %q", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
				}
				if _, ok := r.Context().Deadline(); !ok {
					t.Errorf("request ctx has no deadline")
				}
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read body: %v", err)
				}
				checkWire(t, raw, "qwen3-0.6b")
				return answer(r, c.status, c.body), nil
			})
			h := HTTP{URL: "http://classifier.test/v1/", Model: "qwen3-0.6b", Client: &http.Client{Transport: rt}}
			ctx, cancel := context.WithDeadline(context.Background(), time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC))
			defer cancel()
			out, err := h.Classify(ctx, in)
			if !seen {
				t.Fatalf("no request made")
			}
			if c.bad != (err != nil) || out.Label != c.want {
				t.Fatalf("Classify = %+v, %v; want %q, error %v", out, err, c.want, c.bad)
			}
			if c.name == "status" && !strings.Contains(err.Error(), "500") {
				t.Fatalf("error %v does not name the status", err)
			}
		})
	}
}

func TestLines(t *testing.T) {
	row := func(key, label string, score float64) Judged {
		return Judged{Note: Note{Key: key, Score: score}, Label: label}
	}
	out := JudgeOut{By: ByClassifier, Rel: []Judged{
		row("rule/a", Same, 0.911), row("rule/a", Supersedes, 0.84), row("rule/a", Contradicts, 0.8),
		row("rule/a", Solves, 0.77), row("rule/a", ProblemOf, 0.75), row("rule/a", SeeAlso, 0.72),
		row("rule/a", Unrelated, 0.7), row("rule/a", Near, 0.7),
	}}
	want := []string{
		"rule/b same as rule/a (0.91): a duplicate: keep one (delete it, or kv_link rule/b supersedes rule/a)",
		"rule/b supersedes rule/a (0.84): kv_link rule/b supersedes rule/a",
		"rule/b contradicts rule/a (0.80): tell the owner; link nothing until he decides",
		"rule/b solves rule/a (0.77): kv_link rule/a solved_by rule/b",
		"rule/b problem_of rule/a (0.75): kv_link rule/b problem_of rule/a",
		"rule/b see_also rule/a (0.72): kv_link rule/b see_also rule/a",
		"rule/b unrelated to rule/a (0.70)",
		"rule/b near rule/a (0.70)",
	}
	if got := Lines("rule/b", out); !reflect.DeepEqual(got, want) {
		t.Fatalf("Lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	out = JudgeOut{By: ByNear, Why: "no answer in 1s", Rel: []Judged{row("known/x", Near, 0.5)}}
	want = []string{"known/y near known/x (0.50)", "relations: near only, no classifier label: no answer in 1s"}
	if got := Lines("known/y", out); !reflect.DeepEqual(got, want) {
		t.Fatalf("Lines(near) = %q, want %q", got, want)
	}
}

func TestReadConfig(t *testing.T) {
	const url, model = "http://10.0.0.1:10000/v1", "qwen3-0.6b"
	for _, c := range []struct {
		name  string
		notes map[string]string
		on    bool
		bad   []string
	}{
		{"on", map[string]string{KeyOn: "on", KeyURL: url, KeyModel: model}, true, nil},
		{"ON spaced", map[string]string{KeyOn: " ON ", KeyURL: url, KeyModel: model}, true, nil},
		{"off", map[string]string{KeyOn: "off", KeyURL: "ftp://x"}, false, nil},
		{"absent", map[string]string{KeyURL: url, KeyModel: model}, false, nil},
		{"maybe", map[string]string{KeyOn: "maybe", KeyURL: url, KeyModel: model}, false, []string{KeyOn}},
		{"url missing", map[string]string{KeyOn: "on", KeyModel: model}, false, []string{KeyURL}},
		{"url ftp", map[string]string{KeyOn: "on", KeyURL: "ftp://h/v1", KeyModel: model}, false, []string{KeyURL}},
		{"url no host", map[string]string{KeyOn: "on", KeyURL: "http:///v1", KeyModel: model}, false, []string{KeyURL}},
		{"model empty", map[string]string{KeyOn: "on", KeyURL: url, KeyModel: " "}, false, []string{KeyModel}},
		{"both bad sorted", map[string]string{KeyOn: "on"}, false, []string{KeyModel, KeyURL}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ReadConfig(c.notes)
			if got.On != c.on || !reflect.DeepEqual(got.Bad, c.bad) {
				t.Fatalf("ReadConfig = %+v, want on %v bad %v", got, c.on, c.bad)
			}
			if c.on && (got.URL != url || got.Model != model) {
				t.Fatalf("ReadConfig = %+v, want url %s model %s", got, url, model)
			}
		})
	}
}

func TestWatched(t *testing.T) {
	for key, want := range map[string]bool{
		"rule/x": true, "global/known/x": true, "lesson/x": true, "global/fact/x": true,
		"now/x": false, "hook/rel": false, "global/now/x": false, "rules/x": false,
	} {
		if got := Watched(key); got != want {
			t.Errorf("Watched(%q) = %v, want %v", key, got, want)
		}
	}
}
