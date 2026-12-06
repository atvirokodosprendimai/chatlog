// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"context"
	"errors"
	"fmt"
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

// Run sends nothing pushed before it started, nothing before the client is ready, then each wanted line once, by the
// key the server resolved this project to; another project's line is not sent; it ends with its context.
func TestRunSendsOnlyNewWantedLinesAfterReady(t *testing.T) {
	file := newMemFile(evLine("KEY", "agent/x", 1))
	wake := make(chan struct{})
	ready := make(chan struct{})
	sent := make(chan Notification, 10)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, RunIn{File: file, Watch: chanWatcher{wake}, Ready: ready,
			Filter:   Filter{Projects: []string{"alias"}, Prefixes: []string{"agent/"}},
			Projects: func(context.Context) ([]string, error) { return []string{"KEY"}, nil },
			Send:     func(n Notification) error { sent <- n; return nil }})
	}()
	<-file.sized // Run took its start: what is appended now is new
	file.append(evLine("KEY", "agent/x", 2) + evLine("OTHER", "agent/y", 1))
	close(ready)
	if n := <-sent; n.Content != "agent/x 2 step 2" || n.Meta["project"] != "KEY" {
		t.Fatalf("the first sent is the first new wanted line: %+v", n)
	}
	file.append(evLine("KEY", "agent/x", 3))
	wake <- struct{}{}
	if n := <-sent; n.Content != "agent/x 3 step 3" {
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

// A failed send is logged and the loop goes on; an unknown project key is logged and the given names still match.
func TestRunLogsASendErrorAndGoesOn(t *testing.T) {
	file := newMemFile("")
	wake := make(chan struct{})
	ready := make(chan struct{})
	close(ready)
	logs := make(chan string, 10)
	calls := make(chan Notification, 10)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		_ = Run(ctx, RunIn{File: file, Watch: chanWatcher{wake}, Ready: ready, Log: func(s string) { logs <- s },
			Filter:   Filter{Projects: []string{"alias"}, Prefixes: []string{"agent/"}},
			Projects: func(context.Context) ([]string, error) { return nil, errors.New("server down") },
			Send:     func(n Notification) error { calls <- n; return errors.New("stdout closed") }})
	}()
	<-file.sized
	if l := <-logs; l == "" {
		t.Fatal("the unknown key is logged")
	}
	file.append(evLine("alias", "agent/x", 1) + evLine("alias", "agent/x", 2))
	wake <- struct{}{}
	for i := 1; i <= 2; i++ {
		if n := <-calls; n.Meta["seq"] != fmt.Sprint(i) {
			t.Fatalf("send %d: %+v", i, n)
		}
		if l := <-logs; l == "" {
			t.Fatal("a failed send is logged")
		}
	}
}
