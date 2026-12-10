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

// asks is one question per asked label, "q <label>", in the priority order.
func asks() []Ask {
	var as []Ask
	for _, l := range Asked {
		as = append(as, Ask{Label: l, Question: "q " + l})
	}
	return as
}

// yesTo answers yes to the questions of the labels named, no to every other.
func yesTo(labels ...string) Fake {
	return Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) {
		for _, l := range labels {
			if in.Ask == "q "+l {
				return Yes, nil
			}
		}
		return No, nil
	}}
}

func TestJudgeLabels(t *testing.T) {
	for _, l := range Labels {
		t.Run(l, func(t *testing.T) {
			clk := newClock()
			f := yesTo(l) // unrelated has no question: every answer is no
			out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a", "rule/b"),
				Asks: asks(), Classifier: f, Timer: clk.timer})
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

func TestJudgeFirstYesInOrderWins(t *testing.T) {
	// the earlier question answers last: a reader that took the first yes by arrival would say see_also
	var later sync.WaitGroup
	later.Add(len(Asked) - 1)
	f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) {
		if in.Ask == "q "+Supersedes {
			later.Wait()
			return Yes, nil
		}
		defer later.Done()
		if in.Ask == "q "+SeeAlso || in.Ask == "q "+Same {
			return Yes, nil
		}
		return No, nil
	}}
	out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a"), Asks: asks(),
		Classifier: f, Timer: newClock().timer})
	if out.Rel[0].Label != Supersedes {
		t.Fatalf("label %q, want supersedes (asked before same and see_also)", out.Rel[0].Label)
	}
}

func TestJudgePartialAnswers(t *testing.T) {
	// one question answered, the others fail after it: decide reads what came, Why names what did not
	for _, c := range []struct {
		name, yesTo, failTo, want string
	}{
		{"a first yes decides", Contradicts, "", Contradicts},
		{"an unknown before the yes", Supersedes, Contradicts, Near},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) {
				switch {
				case in.Ask == "q "+c.yesTo:
					return Yes, nil
				case c.failTo == "" || in.Ask == "q "+c.failTo:
					return "", errors.New("slow")
				}
				return No, nil
			}}
			out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a"), Asks: asks(),
				Classifier: f, Timer: newClock().timer})
			if out.Rel[0].Label != c.want || out.Why != "slow" {
				t.Fatalf("out = %+v, want label %q and why slow", out, c.want)
			}
		})
	}
}

func TestDecide(t *testing.T) {
	as := []Ask{{Label: Contradicts}, {Label: Supersedes}, {Label: SeeAlso}}
	for _, c := range []struct {
		got  []string
		want string
	}{
		{[]string{No, No, No}, Near}, // every no, but three relations were never asked: not unrelated
		{[]string{No, Yes, Yes}, Supersedes},
		{[]string{Yes, "", ""}, Contradicts}, // a yes decides though later questions did not answer
		{[]string{No, "", Yes}, Near},        // an unanswered question before the first yes: not known
		{[]string{"", Yes, Yes}, Near},
		{[]string{No, No, ""}, Near},
	} {
		if got := decide(as, c.got); got != c.want {
			t.Errorf("decide(%q) = %q, want %q", c.got, got, c.want)
		}
	}
	all := make([]string, len(Asked))
	for i := range all {
		all[i] = No
	}
	if got := decide(asks(), all); got != Unrelated {
		t.Errorf("decide(every relation asked, every no) = %q, want unrelated", got)
	}
}

func TestJudgeTimeoutIsNear(t *testing.T) {
	clk := newClock()
	clk.c <- time.Time{} // the bound has passed: the test fires the timer
	ended := make(chan struct{}, 3*len(Asked))
	f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) {
		<-ctx.Done() // answers only after Judge cancelled its ctx
		ended <- struct{}{}
		return Yes, ctx.Err()
	}}
	out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a", "rule/b", "rule/c"),
		Asks: asks(), Classifier: f, Timer: clk.timer})
	for range 3 * len(Asked) { // every goroutine ends through the ctx Judge cancels on return (else this waits forever)
		<-ended
	}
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
		return Yes, nil // an answer that comes too late is ignored
	}}
	out := Judge(ctx, JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a", "rule/b"), Asks: asks(), Classifier: f,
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
		{"punct", "Yes!!", nil, `"Yes!!"`},
		{"empty", "", nil, `""`},
		{"word", "maybe", nil, `"maybe"`},
		{"error", "", errors.New("connection refused"), "connection refused"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) { return c.answer, c.err }}
			out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("rule/a"), Asks: asks(),
				Classifier: f, Timer: newClock().timer})
			if out.By != ByNear || len(out.Rel) != 1 || out.Rel[0].Label != Near || !strings.Contains(out.Why, c.why) {
				t.Fatalf("out = %+v, want near, why containing %s", out, c.why)
			}
		})
	}
}

func TestJudgeNoClassifierOrNoQuestion(t *testing.T) {
	var calls atomic.Int32
	f := Fake{Answer: func(context.Context, ClassifyIn) (string, error) { calls.Add(1); return Yes, nil }}
	for _, c := range []struct {
		name string
		in   JudgeIn
		why  string
	}{
		{"no classifier", JudgeIn{Asks: asks()}, "no classifier"},
		{"no question", JudgeIn{Classifier: f}, "no question notes (" + KeyAsk + "<label>)"},
	} {
		c.in.New, c.in.Near, c.in.Timer = Note{Key: "rule/new"}, near("rule/a", "rule/b"), newClock().timer
		out := Judge(context.Background(), c.in)
		if out.By != ByNear || out.Why != c.why || len(out.Rel) != 2 || out.Rel[0].Label != Near || out.Rel[1].Label != Near {
			t.Fatalf("%s: out = %+v, want 2 near rows, why %q", c.name, out, c.why)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("asked %d times with no question", calls.Load())
	}
}

func TestJudgeTakesNearMax(t *testing.T) {
	var calls atomic.Int32
	f := Fake{Answer: func(ctx context.Context, in ClassifyIn) (string, error) {
		calls.Add(1)
		return No, nil
	}}
	out := Judge(context.Background(), JudgeIn{New: Note{Key: "rule/new"}, Near: near("a", "b", "c", "d", "e"),
		Asks: asks(), Classifier: f, Timer: newClock().timer})
	var keys []string
	for _, j := range out.Rel {
		keys = append(keys, j.Key)
	}
	if want := int32(3 * len(Asked)); !reflect.DeepEqual(keys, []string{"a", "b", "c"}) || calls.Load() != want {
		t.Fatalf("judged %v with %d calls, want [a b c] and %d", keys, calls.Load(), want)
	}
}

const realAnswer = `{"id":"chatcmpl-1","object":"chat.completion","model":"qwen3-0.6b",` +
	`"choices":[{"index":0,"message":{"role":"assistant","content":" yes\n"},"finish_reason":"stop"}],` +
	`"usage":{"prompt_tokens":200,"completion_tokens":2}}`

func TestParse(t *testing.T) {
	if a, err := Parse([]byte(realAnswer)); err != nil || a != Yes {
		t.Fatalf("Parse(real) = %q, %v; want yes", a, err)
	}
	if a, err := Parse([]byte(`{"choices":[{"message":{"content":"no"}}]}`)); err != nil || a != No {
		t.Fatalf("Parse(no) = %q, %v; want no", a, err)
	}
	long := strings.Repeat("x", 200)
	garbage := `{"choices":[{"message":{"content":"Yes!! ` + long + `"}}]}`
	if _, err := Parse([]byte(garbage)); err == nil || !strings.Contains(err.Error(), "Yes!!") ||
		strings.Contains(err.Error(), long[:100]) {
		t.Fatalf("Parse(garbage) err = %v, want one naming the content cut to 80 bytes", err)
	}
	if _, err := Parse([]byte(`{"choices":[{"message":{"content":"supersedes"}}]}`)); err == nil {
		t.Fatalf("Parse(a label) gave no error: only yes or no is an answer")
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
		!reflect.DeepEqual(w.StructuredOutputs.Choice, []string{Yes, No}) {
		t.Fatalf("body = %s", raw)
	}
	if len(w.Messages) != 2 || w.Messages[0].Role != "system" || w.Messages[1].Role != "user" {
		t.Fatalf("messages = %+v, want system then user", w.Messages)
	}
	return w
}

func TestBody(t *testing.T) {
	in := ClassifyIn{New: Note{Key: "rule/b", Value: "use B"}, Old: Note{Key: "rule/a", Value: "use A"}, Ask: "Does NEW replace OLD?"}
	raw, err := Body("qwen3-0.6b", in)
	if err != nil {
		t.Fatal(err)
	}
	w := checkWire(t, raw, "qwen3-0.6b")
	for _, l := range Labels { // the question is the note's: the frame names no relation of its own
		if strings.Contains(w.Messages[0].Content, l) {
			t.Fatalf("system line names %q: %s", l, w.Messages[0].Content)
		}
	}
	if got, want := w.Messages[1].Content, "OLD: rule/a: use A\nNEW: rule/b: use B\nQuestion: Does NEW replace OLD?\nAnswer:"; got != want {
		t.Fatalf("user line = %q, want %q", got, want)
	}

	long := strings.Repeat("€", 200) // 3 bytes a rune: 400 bytes falls inside a rune
	raw, err = Body("m", ClassifyIn{New: Note{Key: "k", Value: long}, Old: Note{Key: "o", Value: "x"}, Ask: "q"})
	if err != nil {
		t.Fatal(err)
	}
	w = checkWire(t, raw, "m")
	v := strings.TrimSuffix(strings.TrimPrefix(w.Messages[1].Content, "OLD: o: x\nNEW: k: "), "\nQuestion: q\nAnswer:")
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
	in := ClassifyIn{New: Note{Key: "rule/b", Value: "use B"}, Old: Note{Key: "rule/a", Value: "use A"}, Ask: "q"}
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
		{"yes", 200, content("yes"), Yes, false},
		{"status", 500, "boom", "", true},
		{"garbage", 200, content("Yes!!"), "", true},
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
			if c.bad != (err != nil) || out.Answer != c.want {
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
		lineUnmeasured, // first: before any advice it qualifies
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

	out = JudgeOut{By: ByClassifier, Why: "no answer in 1s", Rel: []Judged{row("known/x", Same, 0.5), row("known/z", Near, 0.4)}}
	want = []string{lineUnmeasured, "known/y same as known/x (0.50): a duplicate: keep one (delete it, or kv_link known/y supersedes known/x)",
		"known/y near known/z (0.40)", "relations: some pairs near, no classifier label: no answer in 1s"}
	if got := Lines("known/y", out); !reflect.DeepEqual(got, want) {
		t.Fatalf("Lines(partial) = %q, want %q", got, want)
	}
}

func TestReadConfig(t *testing.T) {
	const url, model = "http://10.0.0.1:10000/v1", "qwen3-0.6b"
	q := func(l string) string { return KeyAsk + l }
	for _, c := range []struct {
		name  string
		notes map[string]string
		on    bool
		bad   []string
		asks  []Ask
	}{
		{"on", map[string]string{KeyOn: "on", KeyURL: url, KeyModel: model}, true, nil, nil},
		{"ON spaced", map[string]string{KeyOn: " ON ", KeyURL: url, KeyModel: model}, true, nil, nil},
		{"off", map[string]string{KeyOn: "off", KeyURL: "ftp://x"}, false, nil, nil},
		{"absent", map[string]string{KeyURL: url, KeyModel: model}, false, nil, nil},
		{"maybe", map[string]string{KeyOn: "maybe", KeyURL: url, KeyModel: model}, false, []string{KeyOn}, nil},
		{"url missing", map[string]string{KeyOn: "on", KeyModel: model}, false, []string{KeyURL}, nil},
		{"url ftp", map[string]string{KeyOn: "on", KeyURL: "ftp://h/v1", KeyModel: model}, false, []string{KeyURL}, nil},
		{"url no host", map[string]string{KeyOn: "on", KeyURL: "http:///v1", KeyModel: model}, false, []string{KeyURL}, nil},
		{"model empty", map[string]string{KeyOn: "on", KeyURL: url, KeyModel: " "}, false, []string{KeyModel}, nil},
		{"both bad sorted", map[string]string{KeyOn: "on"}, false, []string{KeyModel, KeyURL}, nil},
		{"asks in priority order, blank skipped", map[string]string{KeyOn: "on", KeyURL: url, KeyModel: model,
			q(SeeAlso): " related? ", q(Supersedes): "replaces?", q(Same): " "}, true, nil,
			[]Ask{{Supersedes, "replaces?"}, {SeeAlso, "related?"}}},
		{"ask of no label", map[string]string{KeyOn: "on", KeyURL: url, KeyModel: model, q("newer"): "x?",
			q(Unrelated): "y?"}, false, []string{q("newer"), q(Unrelated)}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ReadConfig(c.notes)
			if got.On != c.on || !reflect.DeepEqual(got.Bad, c.bad) || !reflect.DeepEqual(got.Asks, c.asks) {
				t.Fatalf("ReadConfig = %+v, want on %v bad %v asks %v", got, c.on, c.bad, c.asks)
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
