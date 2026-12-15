// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"github.com/mark3labs/mcp-go/server"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/mcpserver/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The store, the api, kvq and the MCP SDK are not pure, so the domain never sees them: these funcs map their types into
// the domain In values and its Out values back.

// listIn maps the tool table to the names and descriptions the domain lists.
func listIn(tools map[string]*server.ServerTool) domain.ListIn {
	in := domain.ListIn{Tools: make([]domain.Tool, 0, len(tools))}
	for name, t := range tools {
		in.Tools = append(in.Tools, domain.Tool{Name: name, Description: t.Tool.Description})
	}
	return in
}

// dumpIn maps the notes of a read, the scope's whole key (with its label) and the global scope's names.
func dumpIn(in DumpIn) domain.DumpIn {
	out := domain.DumpIn{Notes: make([]domain.Note, len(in.Notes)), Key: in.Key, GlobalProject: store.GlobalProject, GlobalPrefix: store.GlobalPrefix}
	if in.Key != "" {
		out.WholeLabel = project.Short(in.Key)
	}
	for i, n := range in.Notes {
		edges := make([]domain.Edge, len(n.Out))
		for j, e := range n.Out {
			edges[j] = domain.Edge{P: e.P, O: e.O, By: e.By, OProject: e.OProject}
		}
		out.Notes[i] = domain.Note{Key: n.Key, Value: n.Value, Body: n.Body, HasBody: n.HasBody, Deleted: n.DeletedAt != nil,
			Project: n.Project, ExpiresAt: n.ExpiresAt, Out: edges}
	}
	return out
}

// queueRequest maps kv_queue's arguments to the request the server takes.
func queueRequest(a domain.QueueArgsOut) kvq.Request {
	return kvq.Request{Op: a.Op, Project: a.Project, Prefix: a.Prefix, Item: a.Item, Body: a.Body, Order: a.Order, Who: a.Who,
		Seq: a.Seq, Note: a.Note, Cursor: a.Cursor, Limit: a.Limit, Force: a.Force}
}

// writeRequest maps kv_write's arguments to the request the server takes (the project is the caller's to set).
func writeRequest(a domain.WriteArgsOut) api.KVWriteRequest {
	return api.KVWriteRequest{Set: a.Set, Expires: a.Expires, Body: a.Body, IfValue: a.IfValue, Del: a.Del, IfAbsent: a.IfAbsent, Inc: a.Inc, Dec: a.Dec}
}

// linksOf maps the domain's edges to the store's; nil stays nil.
func linksOf(in []domain.Link) []store.Link {
	if in == nil {
		return nil
	}
	out := make([]store.Link, len(in))
	for i, l := range in {
		out[i] = store.Link{S: l.S, P: l.P, O: l.O, By: l.By, OProject: l.OProject}
	}
	return out
}

// rowsOf maps the store's rows of a read to the domain's (label and value).
func rowsOf(in []store.KV) []domain.Row {
	out := make([]domain.Row, len(in))
	for i, kv := range in {
		out[i] = domain.Row{Project: kv.Project, Value: kv.Value}
	}
	return out
}
