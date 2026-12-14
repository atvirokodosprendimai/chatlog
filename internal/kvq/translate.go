// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvq

import (
	"errors"
	"fmt"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The store is not pure, so the domain never sees it: these funcs map its rows, names and refusals into the domain's
// values and back.

// checkIn maps a request and the store's key rules into the domain's check.
func checkIn(r Request) domain.CheckIn {
	return domain.CheckIn{Op: r.Op, Prefix: r.Prefix, Item: r.Item, Who: r.Who, Order: r.Order, Note: r.Note, Cursor: r.Cursor,
		Seq: r.Seq, Limit: r.Limit, GlobalPrefix: store.GlobalPrefix, GlobalProject: store.GlobalProject, Depth: store.KVDepth}
}

// indexIn maps the notes a prefix read returned into the domain's rows.
func indexIn(project, prefix string, kv []store.KV) domain.IndexIn {
	rows := make([]domain.Row, len(kv))
	for i, e := range kv {
		rows[i] = domain.Row{Key: e.Key, Value: e.Value, Body: e.Body, Project: e.Project, Deleted: e.DeletedAt != nil}
	}
	return domain.IndexIn{Prefix: prefix, Project: project, GlobalPrefix: store.GlobalPrefix, GlobalProject: store.GlobalProject, Rows: rows}
}

// headsOf maps the cursor rows to name -> head.
func headsOf(cursors map[string]domain.Row) map[string]string {
	m := make(map[string]string, len(cursors))
	for name, c := range cursors {
		m[name] = c.Value
	}
	return m
}

// refuse is a refusal of the queue in the store's words: it is store.ErrRefused.
func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{store.ErrRefused}, a...)...)
}

// refusal maps the domain's refusal to the store's refused error; any other error passes as it is.
func refusal(err error) error {
	var r *domain.Refusal
	if errors.As(err, &r) {
		return refuse("%s", r.Msg)
	}
	return err
}
