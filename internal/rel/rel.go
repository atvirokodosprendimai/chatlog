// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package rel tells how a note being written relates to the notes nearest it: a small classifier (an OpenAI-compatible
// chat endpoint, named by notes) answers yes or no to one question per relation, each question a note too, within a
// hard bound; the first yes in a fixed order is the label. Past the bound, unreachable, or with an answer that is not
// yes or no, the pair is told as Near (by score only), never an error and never a longer wait. The classifier and the
// timer are ports passed in (internal/rel/rel_words.md says each branch in words). It never writes a link: the model
// links, the owner hears a contradiction. The labels are not measured: a line says so.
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

// The relations of the NEW note to an OLD one.
const (
	Same        = "same"
	Supersedes  = "supersedes"
	Contradicts = "contradicts"
	Solves      = "solves"
	ProblemOf   = "problem_of"
	SeeAlso     = "see_also"
	Unrelated   = "unrelated"
)

// Near is the default label: the note is near by score, its relation is not known (no classifier, no question, or no
// answer within Budget).
const Near = "near"

// Labels are every relation a pair can be told.
var Labels = []string{Same, Supersedes, Contradicts, Solves, ProblemOf, SeeAlso, Unrelated}

// Asked are the relations that are asked, in the order their answers are read: the first yes wins, so a contradiction
// is heard before a replacement and a replacement before a mere relation. Unrelated is never asked: it is every no.
var Asked = []string{Contradicts, Supersedes, Same, Solves, ProblemOf, SeeAlso}

// The two answers a classifier may give (the request's structured_outputs.choice).
const (
	Yes = "yes"
	No  = "no"
)

// Budget is the hard bound of one judgement: every classifier call of it ends by then; past it the default answers.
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

// Ask is one relation and the question that asks it (a note's value, hook/rel/ask/<label>).
type Ask struct {
	Label, Question string
}

// ClassifyIn is one question about one pair: the written note, one nearest note, and the question.
type ClassifyIn struct {
	New, Old Note
	Ask      string
}

// ClassifyOut is the classifier's answer, as given (Judge checks it is Yes or No).
type ClassifyOut struct {
	Answer string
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
	a, err := Parse(raw)
	return ClassifyOut{Answer: a}, err
}

// Fake is a classifier a test drives: Answer is called for each question of each pair.
type Fake struct {
	Answer func(ctx context.Context, in ClassifyIn) (string, error)
}

// Classify returns Answer's word.
func (f Fake) Classify(ctx context.Context, in ClassifyIn) (ClassifyOut, error) {
	a, err := f.Answer(ctx, in)
	return ClassifyOut{Answer: a}, err
}

// Body is the request body for one question (pure): model, temperature 0, max_tokens 8, enable_thinking false, the
// answer forced to yes or no by structured_outputs.choice, a system line that names the task only (the question is
// the note's), and a user line with OLD, NEW and the question.
func Body(model string, in ClassifyIn) ([]byte, error) {
	var r request
	r.Model = model
	r.MaxTokens = 8
	r.StructuredOutputs.Choice = []string{Yes, No}
	r.Messages = []message{
		{Role: "system", Content: system},
		{Role: "user", Content: "OLD: " + in.Old.Key + ": " + cut(in.Old.Value, maxValue) + "\nNEW: " + in.New.Key + ": " +
			cut(in.New.Value, maxValue) + "\nQuestion: " + cut(in.Ask, maxValue) + "\nAnswer:"},
	}
	b, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("classifier body: %w", err)
	}
	return b, nil
}

// Parse reads a chat completion answer (pure): the first choice's content, trimmed, must be yes or no.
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
	w := strings.TrimSpace(a.Choices[0].Message.Content)
	if w != Yes && w != No {
		return "", notAnswer(w)
	}
	return w, nil
}

// The bounds of a request and of what an error repeats.
const (
	maxValue  = 400      // bytes of a note's value (and of a question) sent
	maxAnswer = 64 << 10 // bytes of an answer read
	maxShown  = 80       // bytes of a foreign word repeated in an error
)

// system names the task; what is asked is the question note's alone.
const system = "You compare two memory notes, OLD and NEW, and answer the question about them with yes or no."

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

func notAnswer(w string) error { return fmt.Errorf("not yes or no: %q", cut(w, maxShown)) }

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

// JudgeIn is one written note and its nearest notes (at most NearMax are judged), the questions in the order they are
// read (Config.Asks), and the classifier that answers them. Classifier nil or no Asks: every pair is Near. Budget 0 is
// Budget. Timer nil is the real clock.
type JudgeIn struct {
	New        Note
	Near       []Note
	Asks       []Ask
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

// JudgeOut is each nearest note judged, in the order given, and how; Why names what failed first (an error, an answer
// that is not yes or no, or the bound), never silent.
type JudgeOut struct {
	Rel []Judged
	By  string
	Why string
}

// Why says, when the timer fired first, whyBound + the bound (e.g. "no answer in 1s"); when ctx ended first, whyCtx +
// ctx.Err(); with no question, whyNoAsk.
const (
	whyBound = "no answer in "
	whyCtx   = "ctx: "
	whyNoAsk = "no question notes (" + KeyAsk + "<label>)"
)

// Judge asks every question about every pair at once and returns when all answered, or when the Budget fires or ctx
// ends, whichever is first; then each pair's label is decide's. It never returns an error and never waits past the
// bound. The goroutines it starts end through the ctx it cancels on return, so a Classifier must honour ctx (HTTP
// does, through the request ctx); a late answer is dropped into a buffered channel and ignored.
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
	switch {
	case in.Classifier == nil:
		out.Why = "no classifier"
		return out
	case len(in.Asks) == 0:
		out.Why = whyNoAsk
		return out
	case len(near) == 0:
		return out
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fired, stop := timer(budget)
	defer stop()
	type answer struct {
		i, k int // the pair, the question
		word string
		err  error
	}
	total := len(near) * len(in.Asks)
	ch := make(chan answer, total) // a slot per question: a late goroutine never blocks
	for i, n := range near {
		for k, a := range in.Asks {
			go func() {
				o, err := in.Classifier.Classify(cctx, ClassifyIn{New: in.New, Old: n, Ask: a.Question})
				ch <- answer{i: i, k: k, word: o.Answer, err: err}
			}()
		}
	}
	got := make([][]string, len(near)) // "" until answered yes or no
	for i := range got {
		got[i] = make([]string, len(in.Asks))
	}
	why := func(s string) {
		if out.Why == "" {
			out.Why = s
		}
	}
wait:
	for left := total; left > 0; left-- {
		select {
		case a := <-ch:
			if err := ctx.Err(); err != nil { // the caller's bound wins over an answer that came with it
				why(whyCtx + err.Error())
				break wait
			}
			switch {
			case a.err != nil:
				why(a.err.Error())
			case a.word != Yes && a.word != No:
				why(notAnswer(a.word).Error())
			default:
				got[a.i][a.k] = a.word
			}
		case <-fired:
			why(whyBound + budget.String())
			break wait
		case <-ctx.Done():
			why(whyCtx + ctx.Err().Error())
			break wait
		}
	}
	for i := range out.Rel {
		if l := decide(in.Asks, got[i]); l != Near {
			out.Rel[i].Label = l
			out.By = ByClassifier
		}
	}
	return out
}

// decide reads one pair's answers in the order of asks (pure): the first yes is its label; a question before it not
// answered yes or no makes the pair Near (the order cannot be read past what is not known); every no is Unrelated only
// when every relation of Asked was asked (an unasked contradiction is not a no), else Near.
func decide(asks []Ask, got []string) string {
	for k, a := range asks {
		switch got[k] {
		case Yes:
			return a.Label
		case No:
		default:
			return Near
		}
	}
	if len(asks) < len(Asked) {
		return Near
	}
	return Unrelated
}

// lineUnmeasured opens the lines of a judgement a classifier made: its labels are not measured (main, 2026-12-11).
const lineUnmeasured = "relations: labels are the classifier's yes/no answers to the hook/rel/ask/ notes, not measured: read both notes before you link"

// Lines are what the kv_write answer tells the model (pure): when By is ByClassifier, lineUnmeasured first (before any
// advice it qualifies), then one line per judged note, e.g. "rule/b supersedes rule/a (0.84): kv_link rule/b supersedes
// rule/a", then, when some pair was cut to near, a line naming Why; when By is ByNear, the notes, then a line naming Why.
func Lines(newKey string, out JudgeOut) []string {
	var ls []string
	if out.By == ByClassifier {
		ls = append(ls, lineUnmeasured)
	}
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
	switch {
	case out.By == ByClassifier && out.Why != "": // a pair cut to near by the bound or a bad answer is never silent
		ls = append(ls, "relations: some pairs near, no classifier label: "+out.Why)
	case out.By == ByNear && out.Why != "":
		ls = append(ls, "relations: near only, no classifier label: "+out.Why)
	}
	return ls
}

// Config is what the notes say: On when hook/rel is on; URL and Model of the classifier (hook/classifier/url,
// hook/classifier/model); Asks, the questions of hook/rel/ask/<label>, in the order of Asked; Bad names a key whose
// value does not read (the feature then stays off).
type Config struct {
	On         bool
	URL, Model string
	Asks       []Ask
	Bad        []string
}

// The notes that turn the judgement on, name the classifier and ask it (read for the project, global where it has none).
const (
	KeyOn    = "hook/rel"
	KeyURL   = "hook/classifier/url"
	KeyModel = "hook/classifier/model"
	KeyAsk   = "hook/rel/ask/" // + a label of Asked: the question, e.g. "Does NEW replace OLD, the older way of the same thing?"
)

// ReadConfig reads the notes (pure): key -> value as stored. hook/rel "on" or "off" (case and spaces ignored), absent
// or empty is off; another word is Bad and off. On, these are Bad and keep it off: a URL that does not parse as http(s)
// with a host, an empty model, a question key under KeyAsk whose label is not in Asked. A blank question is not asked.
// No question at all is not Bad: every pair is then Near (the default, as shipped).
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
	for k := range notes {
		if l, ok := strings.CutPrefix(k, KeyAsk); ok && !slices.Contains(Asked, l) {
			c.Bad = append(c.Bad, k)
		}
	}
	for _, l := range Asked {
		if q := strings.TrimSpace(notes[KeyAsk+l]); q != "" {
			c.Asks = append(c.Asks, Ask{Label: l, Question: q})
		}
	}
	slices.Sort(c.Bad)
	if c.On = len(c.Bad) == 0; !c.On {
		c.Asks = nil
	}
	return c
}
