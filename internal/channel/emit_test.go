// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// chanWatcher is the fake Watcher: Wait returns when the test sends on wake.
type chanWatcher struct{ wake chan struct{} }

func (w chanWatcher) Wait(ctx context.Context) error {
	select {
	case <-w.wake:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func evLine(project, prefix string, seq int) string {
	return fmt.Sprintf(`{"project":%q,"prefix":%q,"seq":%d,"key":"%s/%06d","item":"step %d","at":"2026-12-06T21:00:00Z"}`+"\n", project, prefix, seq, prefix, seq, seq)
}

// Run sends nothing pushed before it started, then each wanted line once, by the key the server resolved this project
// to; another project's line is not sent; it ends with its context.
func TestRunSendsOnlyNewWantedLines(t *testing.T) {
	file := newMemFile(evLine("KEY", "team/x", 1))
	wake := make(chan struct{})
	ready := make(chan struct{})
	sent := make(chan Notification, 10)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, RunIn{File: file, Watch: chanWatcher{wake}, Ready: ready,
			Filter:   Filter{Projects: []string{"alias"}, Prefixes: []string{"team/"}},
			Projects: func(context.Context) ([]string, error) { return []string{"KEY"}, nil },
			Send:     func(n Notification) error { sent <- n; return nil }})
	}()
	<-file.sized // Run took its start: what is appended now is new
	file.append(evLine("KEY", "team/x", 2) + evLine("OTHER", "team/y", 1))
	close(ready)
	if n := <-sent; n.Content != "team/x 2 step 2" || n.Meta["project"] != "KEY" {
		t.Fatalf("the first sent is the first new wanted line: %+v", n)
	}
	file.append(evLine("KEY", "team/x", 3))
	wake <- struct{}{}
	if n := <-sent; n.Content != "team/x 3 step 3" {
		t.Fatalf("a line appended later is sent after the watcher wakes: %+v", n)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run ends with its context: %v", err)
	}
	if len(sent) != 0 {
		t.Fatalf("nothing else was sent (the old line, another project's): %+v", <-sent)
	}
}

// Before Ready, Run takes its start and reads nothing more: the file's length is asked once, and a context that ends
// before the client is ready ends Run with nothing sent.
func TestRunReadsNothingBeforeReady(t *testing.T) {
	file := newMemFile("")
	sent := make(chan Notification, 10)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, RunIn{File: file, Watch: chanWatcher{make(chan struct{})}, Ready: make(chan struct{}),
			Filter: Filter{Projects: []string{"KEY"}, Prefixes: []string{"team/"}},
			Send:   func(n Notification) error { sent <- n; return nil }})
	}()
	<-file.sized
	file.append(evLine("KEY", "team/x", 1))
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run ends with its context: %v", err)
	}
	if n := file.calls(); n != 1 || len(sent) != 0 {
		t.Fatalf("before Ready: one Size (the start), nothing sent; got %d Size calls, %d sent", n, len(sent))
	}
}

// A failed send is logged and the loop goes on. A project key the server cannot give yet is logged once and asked
// again at the next turn; until it answers, the given names still match, and after it the key matches too.
func TestRunLogsASendErrorAndAsksForTheKeyAgain(t *testing.T) {
	file := newMemFile("")
	wake := make(chan struct{})
	logs := make(chan string, 10)
	calls := make(chan Notification, 10)
	asked := 0
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		_ = Run(ctx, RunIn{File: file, Watch: chanWatcher{wake}, Log: func(s string) { logs <- s },
			Filter: Filter{Projects: []string{"alias"}, Prefixes: []string{"team/"}},
			Projects: func(context.Context) ([]string, error) {
				if asked++; asked == 1 {
					return nil, errors.New("server down")
				}
				return []string{"KEY"}, nil
			},
			Send: func(n Notification) error { calls <- n; return errors.New("stdout closed") }})
	}()
	<-file.sized
	if l := <-logs; !strings.Contains(l, "server down") {
		t.Fatalf("the unknown key is logged: %q", l)
	}
	file.append(evLine("alias", "team/x", 1) + evLine("KEY", "team/x", 2))
	wake <- struct{}{}
	for i, project := range []string{"alias", "KEY"} {
		if n := <-calls; n.Meta["seq"] != fmt.Sprint(i+1) || n.Meta["project"] != project {
			t.Fatalf("send %d: %+v", i+1, n)
		}
		if l := <-logs; !strings.Contains(l, "stdout closed") {
			t.Fatalf("a failed send is logged: %q", l)
		}
	}
}

// The wake's follow lines are asked for like the key: until they answer, no scoped knowledge is sent; then a followed
// scope's is, another scope's is not.
func TestRunAsksForTheFollowLinesAndSendsOnlyAFollowedScopesKnowledge(t *testing.T) {
	file := newMemFile("")
	wake := make(chan struct{})
	logs := make(chan string, 10)
	calls := make(chan Notification, 10)
	asked := 0
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	know := func(key, scope string) string {
		return `{"project":"global","prefix":"knowledge","key":"` + key + `","item":"knowledge: ` + key + ` - h","kind":"memo","islands":["` + scope + `"]}` + "\n"
	}
	go func() {
		_ = Run(ctx, RunIn{File: file, Watch: chanWatcher{wake}, Log: func(s string) { logs <- s },
			Filter: Filter{Projects: []string{"KEY"}, Knowledge: true, Roles: zoned},
			Follows: func(context.Context) (FollowsOut, error) {
				if asked++; asked == 1 {
					return FollowsOut{}, errors.New("server down")
				}
				return FollowsOut{All: []string{"zone/north"}}, nil
			},
			Send: func(n Notification) error { calls <- n; return nil }})
	}()
	<-file.sized
	if l := <-logs; !strings.Contains(l, "server down") || !strings.Contains(l, "follow") {
		t.Fatalf("the unknown follow lines are logged: %q", l)
	}
	file.append(know("memo/a", "south") + know("memo/b", "north"))
	wake <- struct{}{}
	if n := <-calls; n.Meta["key"] != "memo/b" {
		t.Fatalf("only the followed scope's line: %+v", n)
	}
	select {
	case n := <-calls:
		t.Fatalf("one line only, got another: %+v", n)
	default:
	}
}

// In scoped mode the own node comes from the project's own follow lines (FollowsOut.Own), not from the lines of both
// layers (All): a line of a node only All follows is not sent.
func TestRunTakesTheOwnNodeFromTheOwnFollowLinesOnly(t *testing.T) {
	file := newMemFile("")
	wake := make(chan struct{})
	calls := make(chan Notification, 10)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	know := func(key, scope string) string {
		return `{"project":"global","prefix":"knowledge","key":"` + key + `","item":"knowledge: ` + key + ` - h","kind":"memo","islands":["` + scope + `"]}` + "\n"
	}
	go func() {
		_ = Run(ctx, RunIn{File: file, Watch: chanWatcher{wake}, Log: func(string) {},
			Filter: Filter{Projects: []string{"KEY"}, Knowledge: true, Roles: zoned, Mode: ModeScoped},
			Follows: func(context.Context) (FollowsOut, error) {
				return FollowsOut{All: []string{"zone/north", "zone/south"}, Own: []string{"zone/north"}}, nil
			},
			Send: func(n Notification) error { calls <- n; return nil }})
	}()
	<-file.sized
	file.append(know("memo/a", "south") + know("memo/b", "north"))
	wake <- struct{}{}
	if n := <-calls; n.Meta["key"] != "memo/b" {
		t.Fatalf("only the own node's line: %+v", n)
	}
	select {
	case n := <-calls:
		t.Fatalf("one line only, got another: %+v", n)
	default:
	}
}

// The knowledge mode note is asked for like the follow lines: until it answers the mode is all; once it says scoped,
// only the own node's line is sent (not an unscoped one, not another node's).
func TestRunAsksForTheModeAndInScopedModeSendsOnlyTheOwnNodesKnowledge(t *testing.T) {
	file := newMemFile("")
	wake := make(chan struct{})
	logs := make(chan string, 10)
	calls := make(chan Notification, 10)
	asked := 0
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	know := func(key, scopes string) string {
		return `{"project":"global","prefix":"knowledge","key":"` + key + `","item":"knowledge: ` + key + ` - h","kind":"memo","islands":[` + scopes + `]}` + "\n"
	}
	go func() {
		_ = Run(ctx, RunIn{File: file, Watch: chanWatcher{wake}, Log: func(s string) { logs <- s },
			Filter: Filter{Projects: []string{"KEY"}, Knowledge: true, Roles: zoned, OwnFollows: []string{"zone/north"}},
			Mode: func(context.Context) (string, error) {
				if asked++; asked == 1 {
					return "", errors.New("server down")
				}
				return "scoped", nil
			},
			Send: func(n Notification) error { calls <- n; return nil }})
	}()
	<-file.sized
	if l := <-logs; !strings.Contains(l, "server down") || !strings.Contains(l, "mode") {
		t.Fatalf("the unknown mode is logged: %q", l)
	}
	file.append(know("memo/a", "") + know("memo/b", `"common"`) + know("memo/c", `"north"`))
	wake <- struct{}{}
	if n := <-calls; n.Meta["key"] != "memo/c" {
		t.Fatalf("only the own node's line: %+v", n)
	}
	select {
	case n := <-calls:
		t.Fatalf("one line only, got another: %+v", n)
	default:
	}
}
