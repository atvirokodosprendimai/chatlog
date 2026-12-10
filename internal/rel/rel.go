// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package rel tells how a note being written relates to the notes nearest it: a small classifier (an OpenAI-compatible
// chat endpoint, named by notes) answers one label per pair, within a hard bound; past the bound, unreachable or with an
// answer that is not a label, the pair is told as Near (by score only), never an error and never a longer wait. It is
// pure over its ports: the classifier and the timer are passed in (internal/rel/rel_words.md says each branch in words).
// It never writes a link: the model links, the owner hears a contradiction.
package rel

import (
	"context"
	"net/http"
	"time"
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
func Watched(key string) bool { panic("rel: Watched not built yet") }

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
	panic("rel: HTTP not built yet")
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
func Body(model string, in ClassifyIn) ([]byte, error) { panic("rel: Body not built yet") }

// Parse reads a chat completion answer (pure): the first choice's content, trimmed, must be one of Labels.
func Parse(body []byte) (string, error) { panic("rel: Parse not built yet") }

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
func Judge(ctx context.Context, in JudgeIn) JudgeOut { panic("rel: Judge not built yet") }

// Lines are what the kv_write answer tells the model (pure), one per judged note, e.g.
// "rule/b supersedes rule/a (0.84): kv_link rule/b supersedes rule/a"; and, when By is ByNear, a last line naming Why.
func Lines(newKey string, out JudgeOut) []string { panic("rel: Lines not built yet") }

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
func ReadConfig(notes map[string]string) Config { panic("rel: ReadConfig not built yet") }
