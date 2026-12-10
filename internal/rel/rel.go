// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package rel tells how a note being written relates to the notes nearest it: a small classifier (an OpenAI-compatible
// chat endpoint, named by notes) answers one label per pair, within a hard bound; past the bound, unreachable or with an
// answer that is not a label, the pair is told as Near (by score only), never an error and never a longer wait. It is
// pure over its ports: the classifier and the timer are passed in (internal/rel/rel_words.md says each branch in words).
// It never writes a link: the model links, the owner hears a contradiction.
package rel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The labels a classifier may answer: the relation of the NEW note to an OLD one.
const (
	Same        = "same"
	Supersedes  = "supersedes"
	Contradicts = "contradicts"
	Solves      = "solves"
	ProblemOf   = "problem_of"
	SeeAlso     = "see_also"
	Unrelated   = "unrelated"
)

// Near is the default label: the note is near by score, its relation is not known (no classifier, or it did not answer
// a label within Budget).
const Near = "near"

// Labels are the classifier's choices, in this order (the request's structured_outputs.choice).
var Labels = []string{Same, Supersedes, Contradicts, Solves, ProblemOf, SeeAlso, Unrelated}

// Budget is the hard bound of one judgement: every classifier call of it ends by then (the owner, 2026-12-11: "per 1s").
const Budget = time.Second

// NearMax is how many nearest notes a written note is judged against.
const NearMax = 3

// Shelves are the key prefixes whose writes are judged, and whose notes may be nearest (a global/ key counts under its
// bare prefix).
var Shelves = []string{"rule/", "known/", "lesson/", "fact/"}

// Watched says whether a key (as written, global/ or not) is under one of Shelves.
func Watched(key string) bool {
	k := strings.TrimPrefix(key, "global/")
	for _, s := range Shelves {
		if strings.HasPrefix(k, s) {
			return true
		}
	}
	return false
}

// Note is one note: its key, its value (the head), and for a nearest note its nearness to the written one, 0 to 1.
type Note struct {
	Key, Value string
	Score      float64
}

// ClassifyIn is one pair to judge: the written note and one nearest note.
type ClassifyIn struct {
	New, Old Note
}

// ClassifyOut is the classifier's label for one pair, as answered (Judge checks it is one of Labels).
type ClassifyOut struct {
	Label string
}

// Classifier is the port: the Real one is HTTP; a test passes a Fake, so no test reaches the network.
type Classifier interface {
	Classify(ctx context.Context, in ClassifyIn) (ClassifyOut, error)
}

// HTTP is the Real classifier: POST URL + "/chat/completions" (URL ends in /v1) with Body; Client nil uses a client
// whose Timeout is Budget (an OS wait: wall time).
type HTTP struct {
	URL, Model string
	Client     *http.Client
}

// Classify asks the endpoint once.
func (h HTTP) Classify(ctx context.Context, in ClassifyIn) (ClassifyOut, error) {
	body, err := Body(h.Model, in)
	if err != nil {
		return ClassifyOut{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(h.URL, "/")+"/chat/completions",
		bytes.NewReader(body))
	if err != nil {
		return ClassifyOut{}, fmt.Errorf("classifier: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	c := h.Client
	if c == nil {
		c = &http.Client{Timeout: Budget}
	}
	resp, err := c.Do(req)
	if err != nil {
		return ClassifyOut{}, fmt.Errorf("classifier: %w", err)
	}
	// The answer is read (or failed) before the close: a close error changes nothing a caller can act on.
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return ClassifyOut{}, fmt.Errorf("classifier: read answer: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return ClassifyOut{}, fmt.Errorf("classifier: status %d: %s", resp.StatusCode, cut(string(raw), maxShown))
	}
	l, err := Parse(raw)
	return ClassifyOut{Label: l}, err
}

// Fake is a classifier a test drives: Answer is called for each pair.
type Fake struct {
	Answer func(ctx context.Context, in ClassifyIn) (string, error)
}

// Classify returns Answer's label.
func (f Fake) Classify(ctx context.Context, in ClassifyIn) (ClassifyOut, error) {
	l, err := f.Answer(ctx, in)
	return ClassifyOut{Label: l}, err
}

// Body is the request body for one pair (pure): model, temperature 0, max_tokens 8, enable_thinking false, the labels
// forced by structured_outputs.choice, a system line that defines each label and a user line with OLD and NEW.
func Body(model string, in ClassifyIn) ([]byte, error) {
	var r request
	r.Model = model
	r.MaxTokens = 8
	r.StructuredOutputs.Choice = Labels
	r.Messages = []message{
		{Role: "system", Content: system},
		{Role: "user", Content: "OLD: " + in.Old.Key + ": " + cut(in.Old.Value, maxValue) + "\nNEW: " + in.New.Key + ": " +
			cut(in.New.Value, maxValue) + "\nLabel:"},
	}
	b, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("classifier body: %w", err)
	}
	return b, nil
}

// Parse reads a chat completion answer (pure): the first choice's content, trimmed, must be one of Labels.
func Parse(body []byte) (string, error) {
	var a struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &a); err != nil {
		return "", fmt.Errorf("classifier answer: %w", err)
	}
	if len(a.Choices) == 0 {
		return "", fmt.Errorf("classifier answer has no choices: %s", cut(string(body), maxShown))
	}
	l := strings.TrimSpace(a.Choices[0].Message.Content)
	if !slices.Contains(Labels, l) {
		return "", notLabel(l)
	}
	return l, nil
}

// The bounds of a request and of what an error repeats.
const (
	maxValue  = 400      // bytes of a note's value sent
	maxAnswer = 64 << 10 // bytes of an answer read
	maxShown  = 80       // bytes of a foreign word repeated in an error
)

// system defines each label in one clause; the user line then names OLD and NEW.
const system = "Classify how the NEW note relates to the OLD note. Answer one label. " +
	"same = NEW says the same thing as OLD; " +
	"supersedes = NEW replaces OLD, OLD is the older way; " +
	"contradicts = NEW says the opposite of OLD and both claim to be current; " +
	"solves = NEW is the solution of the problem OLD names; " +
	"problem_of = NEW is a problem that belongs to OLD's situation or tool; " +
	"see_also = related, nothing stronger; " +
	"unrelated = not about the same thing."

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type request struct {
	Model              string  `json:"model"`
	Temperature        float64 `json:"temperature"`
	MaxTokens          int     `json:"max_tokens"`
	ChatTemplateKwargs struct {
		EnableThinking bool `json:"enable_thinking"`
	} `json:"chat_template_kwargs"`
	StructuredOutputs struct {
		Choice []string `json:"choice"`
	} `json:"structured_outputs"`
	Messages []message `json:"messages"`
}

func notLabel(w string) error { return fmt.Errorf("not a label: %q", cut(w, maxShown)) }

// cut keeps at most n bytes of s, ending on a rune boundary.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func realTimer(d time.Duration) (<-chan time.Time, func() bool) {
	t := time.NewTimer(d)
	return t.C, t.Stop
}

// Timer is the clock port of Judge: it fires once after d; stop releases it. nil uses a real time.Timer.
type Timer func(d time.Duration) (fired <-chan time.Time, stop func() bool)

// JudgeIn is one written note and its nearest notes (at most NearMax are judged). Classifier nil: every pair is Near.
// Budget 0 is Budget. Timer nil is the real clock.
type JudgeIn struct {
	New        Note
	Near       []Note
	Classifier Classifier
	Budget     time.Duration
	Timer      Timer
}

// Judged is one nearest note with the label it got: one of Labels, or Near.
type Judged struct {
	Note
	Label string
}

// The ways a judgement was made.
const (
	ByClassifier = "classifier" // at least one pair got a label
	ByNear       = "near"       // no pair did: Why says why
)

// JudgeOut is each nearest note judged, in the order given, and how; Why names what failed (the first error, or the
// Why says, when the timer fired first, whyBound + the bound (e.g. "no answer in 1s"); when ctx ended first, whyCtx +
// ctx.Err().
const (
	whyBound = "no answer in "
	whyCtx   = "ctx: "
)

// bound), never silent.
type JudgeOut struct {
	Rel []Judged
	By  string
	Why string
}

// Judge asks the classifier about every pair at once and returns when all answered, or when the Budget fires or ctx
// ends, whichever is first: a pair not answered by then, answered with an error or with a word that is not a label, is
// Near. It never returns an error and never waits past the bound. The goroutines it starts end through the ctx it
// cancels on return, so a Classifier must honour ctx (HTTP does, through the request ctx); a late answer is dropped
// into a buffered channel and ignored.
func Judge(ctx context.Context, in JudgeIn) JudgeOut {
	budget := in.Budget
	if budget <= 0 {
		budget = Budget
	}
	timer := in.Timer
	if timer == nil {
		timer = realTimer
	}
	near := in.Near
	if len(near) > NearMax {
		near = near[:NearMax]
	}
	out := JudgeOut{Rel: make([]Judged, len(near)), By: ByNear}
	for i, n := range near {
		out.Rel[i] = Judged{Note: n, Label: Near}
	}
	if in.Classifier == nil {
		out.Why = "no classifier"
		return out
	}
	if len(near) == 0 {
		return out
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fired, stop := timer(budget)
	defer stop()
	type answer struct {
		i     int
		label string
		err   error
	}
	ch := make(chan answer, len(near)) // a slot per pair: a late goroutine never blocks
	for i, n := range near {
		go func() {
			o, err := in.Classifier.Classify(cctx, ClassifyIn{New: in.New, Old: n})
			ch <- answer{i: i, label: o.Label, err: err}
		}()
	}
	why := func(s string) {
		if out.Why == "" {
			out.Why = s
		}
	}
	labelled := false
wait:
	for left := len(near); left > 0; left-- {
		select {
		case a := <-ch:
			if err := ctx.Err(); err != nil { // the caller's bound wins over an answer that came with it
				why(whyCtx + err.Error())
				break wait
			}
			switch {
			case a.err != nil:
				why(a.err.Error())
			case !slices.Contains(Labels, a.label):
				why(notLabel(a.label).Error())
			default:
				out.Rel[a.i].Label = a.label
				labelled = true
			}
		case <-fired:
			why(whyBound + budget.String())
			break wait
		case <-ctx.Done():
			why(whyCtx + ctx.Err().Error())
			break wait
		}
	}
	if labelled {
		out.By = ByClassifier
	}
	return out
}

// Lines are what the kv_write answer tells the model (pure), one per judged note, e.g.
// "rule/b supersedes rule/a (0.84): kv_link rule/b supersedes rule/a"; and, when By is ByNear, a last line naming Why.
func Lines(newKey string, out JudgeOut) []string {
	var ls []string
	for _, j := range out.Rel {
		n, o, s := newKey, j.Key, fmt.Sprintf("%.2f", j.Score)
		var l string
		switch j.Label {
		case Same:
			l = fmt.Sprintf("%s same as %s (%s): a duplicate: keep one (delete it, or kv_link %s supersedes %s)", n, o, s, n, o)
		case Supersedes:
			l = fmt.Sprintf("%s supersedes %s (%s): kv_link %s supersedes %s", n, o, s, n, o)
		case Contradicts:
			l = fmt.Sprintf("%s contradicts %s (%s): tell the owner; link nothing until he decides", n, o, s)
		case Solves:
			l = fmt.Sprintf("%s solves %s (%s): kv_link %s solved_by %s", n, o, s, o, n)
		case ProblemOf:
			l = fmt.Sprintf("%s problem_of %s (%s): kv_link %s problem_of %s", n, o, s, n, o)
		case SeeAlso:
			l = fmt.Sprintf("%s see_also %s (%s): kv_link %s see_also %s", n, o, s, n, o)
		case Unrelated:
			l = fmt.Sprintf("%s unrelated to %s (%s)", n, o, s)
		default: // Near, and any word that is not a label
			l = fmt.Sprintf("%s near %s (%s)", n, o, s)
		}
		ls = append(ls, l)
	}
	if out.By == ByNear && out.Why != "" {
		ls = append(ls, "relations: near only, no classifier label: "+out.Why)
	}
	return ls
}

// Config is what the notes say: On when hook/rel is on; URL and Model of the classifier (hook/classifier/url,
// hook/classifier/model); Bad names a key whose value does not read (the feature then stays off).
type Config struct {
	On         bool
	URL, Model string
	Bad        []string
}

// The notes that turn the judgement on and name the classifier (read for the project, global where it has none).
const (
	KeyOn    = "hook/rel"
	KeyURL   = "hook/classifier/url"
	KeyModel = "hook/classifier/model"
)

// ReadConfig reads the notes (pure): key -> value as stored, keys as KeyOn/KeyURL/KeyModel. hook/rel "on" or "off"
// (case and spaces ignored); another word is Bad and off. On without a URL that parses as http(s) is Bad and off. An
// empty model is Bad and off.
func ReadConfig(notes map[string]string) Config {
	switch strings.ToLower(strings.TrimSpace(notes[KeyOn])) {
	case "on":
	case "", "off":
		return Config{}
	default:
		return Config{Bad: []string{KeyOn}}
	}
	c := Config{URL: strings.TrimSpace(notes[KeyURL]), Model: strings.TrimSpace(notes[KeyModel])}
	if u, err := url.Parse(c.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		c.Bad = append(c.Bad, KeyURL)
	}
	if c.Model == "" {
		c.Bad = append(c.Bad, KeyModel)
	}
	slices.Sort(c.Bad)
	c.On = len(c.Bad) == 0
	return c
}
