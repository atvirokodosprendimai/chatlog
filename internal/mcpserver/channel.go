// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/channel"
	"github.com/atvirokodosprendimai/chatlog/internal/mcpserver/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// ChannelIn turns the Claude Code channel on and says where the push events are and which prefixes this session wants
// (none given: the channel role's); Knowledge also sends the knowledge lines (new global notes under the knowledge
// prefixes, solved gaps and their solutions; a scope's only when this project's wake follows it). Roles are the
// resolved roles (zero: the defaults).
type ChannelIn struct {
	On         bool
	EventsPath string
	Prefixes   []string
	Knowledge  bool
	Roles      system.Roles
	// Session is this session's own id, from the env CLAUDE_CODE_SESSION_ID that Claude Code gives its MCP children ("" when
	// it is not set: an agent's push is then sent whoever coordinates the agent).
	Session string
}

// ServeIn is what the stdio MCP server is started with.
type ServeIn struct {
	Client  *api.Client
	Version string
	Channel ChannelIn
}

// ChannelSwitch reads the --channel / CHATLOG_CHANNEL word: on, 1, true, yes or empty is on; off, 0, false, no is off. Any
// other word is off with a warning: a word the server cannot read must never stop the MCP server and its tools.
func ChannelSwitch(v string) (on bool, warn string) {
	return switchWord("the channel", "--channel / CHATLOG_CHANNEL", v)
}

// KnowledgeSwitch reads the --channel-knowledge / CHATLOG_CHANNEL_KNOWLEDGE word as ChannelSwitch reads its own.
func KnowledgeSwitch(v string) (on bool, warn string) {
	return switchWord("knowledge in the channel", "--channel-knowledge / CHATLOG_CHANNEL_KNOWLEDGE", v)
}

// switchWord is the one parser of an on/off word: what, the thing switched; flag, where the word came from.
func switchWord(what, flag, v string) (on bool, warn string) {
	out := domain.Switch(domain.SwitchIn{What: what, Flag: flag, Word: v})
	return out.On, out.Warn
}

// Serve runs until stdin closes, SIGTERM or SIGINT. With the channel on, the session's own project's and the global
// queue pushes under the wanted prefixes are sent to Claude Code as notifications/claude/channel events.
func Serve(in ServeIn) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	cwd, _ := os.Getwd()
	here := hereOf(in.Client, cwd) // the one resolver: chat_tail's default, every kv call's, and the channel's filter
	st := stdioIn{Server: newServerFor(in.Client, in.Version, here), Stdin: os.Stdin, Stdout: os.Stdout,
		Log: func(s string) { fmt.Fprintln(os.Stderr, s) }}
	ch, err := channelFor(channelForIn{Ctx: ctx, Channel: in.Channel, Here: here, Client: in.Client})
	if err != nil {
		st.Log("chatlog mcp: the channel is off: " + err.Error())
	}
	st.Channel = ch
	return serve(ctx, st)
}

// channelForIn is what the emitter is made from: the switch and its file, this session's project, the server to ask.
type channelForIn struct {
	Ctx     context.Context
	Channel ChannelIn
	Here    project.ID
	Client  *api.Client
}

// channelFor makes the emitter's ports, or nil when the channel is off. The watcher is made first, before the emitter
// takes the file's length, so nothing appended in between is missed; a watcher that cannot be made (no inotify on this
// system, no data dir) is the error, and the server runs without the channel.
func channelFor(in channelForIn) (*channel.RunIn, error) {
	if !in.Channel.On {
		return nil, nil
	}
	w, err := channel.Watch(channel.WatchIn{Ctx: in.Ctx, Path: in.Channel.EventsPath})
	if err != nil {
		return nil, err
	}
	prefixes := in.Channel.Prefixes
	if len(prefixes) == 0 {
		prefixes = in.Channel.Roles.List("channel")
	}
	run := &channel.RunIn{File: channel.OSFile{Path: in.Channel.EventsPath}, Watch: w,
		Filter: channel.Filter{Projects: []string{in.Here.Key}, Prefixes: prefixes, Knowledge: in.Channel.Knowledge, Roles: in.Channel.Roles},
		Projects: func(ctx context.Context) ([]string, error) {
			out, err := in.Client.Project(ctx, api.ProjectIn{Name: in.Here.Key})
			return []string{out.Key}, err
		}}
	if in.Channel.Session != "" {
		run.Filter.Session = in.Channel.Session
		run.Coord = func(ctx context.Context, project, agent string) (string, error) {
			return coordNote(ctx, in.Client, project, agent)
		}
		run.Born = func(ctx context.Context, session string) (string, error) {
			out, err := in.Client.Born(ctx, api.BornIn{Session: session})
			return out.Source, err
		}
	}
	if in.Channel.Knowledge {
		run.Follows = func(ctx context.Context) (channel.FollowsOut, error) {
			return followPrefixes(ctx, in.Client, in.Here.Key, in.Channel.Roles)
		}
		run.Window = func(ctx context.Context) (string, error) { return windowNote(ctx, in.Client, in.Channel.Roles) }
		run.Mode = func(ctx context.Context) (string, error) {
			return modeNote(ctx, in.Client, in.Here.Key, in.Channel.Roles)
		}
	}
	return run, nil
}

// followPrefixes reads the wake list of this project through the server (the global layer, then the project's own,
// both under the wake role's prefix) and returns the prefixes of its follow lines, as `chatlog wake` reads them: All
// those of both layers, Own those of the project's own layer alone (the same layering with no global rows), which is
// where the session's own node comes from.
func followPrefixes(ctx context.Context, c *api.Client, project string, roles system.Roles) (channel.FollowsOut, error) {
	global, err := c.KVRead(ctx, api.KVReadRequest{Project: store.GlobalProject, Prefixes: []string{wake.ListPrefixFor(roles)}})
	if err != nil {
		return channel.FollowsOut{}, err
	}
	own, err := c.KVRead(ctx, api.KVReadRequest{Project: project, Prefixes: []string{wake.ProjectListPrefixFor(roles)}})
	if err != nil {
		return channel.FollowsOut{}, err
	}
	all := wake.Layer(wake.LayerIn{Global: global, Own: own, Project: project, Roles: roles}).FollowPrefixes()
	mine := wake.Layer(wake.LayerIn{Own: own, Project: project, Roles: roles}).FollowPrefixes()
	return channel.FollowsOut{All: all, Own: mine}, nil
}

// windowNote reads the knowledge window note (channel.KnowledgeWindowNote of the roles) through the server: its value,
// or "" when there is no such note (the channel then keeps its default window).
func windowNote(ctx context.Context, c *api.Client, r system.Roles) (string, error) {
	kvs, err := c.KVRead(ctx, api.KVReadRequest{Project: store.GlobalProject, Keys: []string{channel.KnowledgeWindowNote(r)}})
	if err != nil || len(kvs) == 0 {
		return "", err
	}
	return kvs[0].Value, nil
}

// coordNote reads the note that names the session coordinating an agent (channel.CoordNotePrefix + agent) in the project
// through the server: its value, or "" when the project has no such note (a global row of that key is not the project's).
func coordNote(ctx context.Context, c *api.Client, project, agent string) (string, error) {
	kvs, err := c.KVRead(ctx, api.KVReadRequest{Project: project, Keys: []string{channel.CoordNotePrefix + agent}})
	if err != nil {
		return "", err
	}
	return domain.OwnRow(domain.OwnRowIn{Rows: rowsOf(kvs), GlobalProject: store.GlobalProject}).Value, nil
}

// modeNote reads the knowledge mode note (channel.KnowledgeModeNote of the roles) through the server: the session's
// project's own note, else the note of a project it uses (the read kv_read does for a project with a uses note), else the
// global one; "" when none has it (the channel then keeps ModeAll). Two reads, because a row does not say over the wire
// whether it is the project's own or a used project's (both carry a label, not the key the session names its project
// by): the plain read answers only the own row or, where the project has none, the global row; the read with uses adds
// the used projects' rows.
func modeNote(ctx context.Context, c *api.Client, project string, r system.Roles) (string, error) {
	req := api.KVReadRequest{Project: project, Keys: []string{channel.KnowledgeModeNote(r)}}
	own, err := c.KVRead(ctx, req)
	if err != nil {
		return "", err
	}
	if o := domain.OwnRow(domain.OwnRowIn{Rows: rowsOf(own), GlobalProject: store.GlobalProject}); o.Found {
		return o.Value, nil
	}
	req.Uses = true
	used, err := c.KVReadWithUses(ctx, req)
	if err != nil {
		return "", err
	}
	return domain.PickMode(domain.PickModeIn{Plain: rowsOf(own), WithUses: rowsOf(used.Keys), GlobalProject: store.GlobalProject}).Value, nil
}

// stdioIn is the stdio server joined to its streams and, when Channel is set, to the emitter.
type stdioIn struct {
	Server  *server.MCPServer
	Stdin   io.Reader
	Stdout  io.Writer
	Log     func(string)
	Channel *channel.RunIn
}

// serve runs the stdio server until ctx ends or stdin closes. With a channel it declares the capability, opens Ready when
// the client says notifications/initialized (nothing reaches a client before it has the initialize answer), and runs
// the emitter beside the server until the server ends.
func serve(ctx context.Context, in stdioIn) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if in.Channel != nil {
		server.WithExperimental(map[string]any{channel.Capability: map[string]any{}})(in.Server)
		ready := make(chan struct{})
		var once sync.Once
		in.Server.AddNotificationHandler(string(mcp.MethodNotificationInitialized), func(context.Context, mcp.JSONRPCNotification) {
			once.Do(func() { close(ready) })
		})
		run := *in.Channel
		run.Ready, run.Log = ready, in.Log
		run.Send = func(n channel.Notification) error {
			// mcp-go queues it for the stdout writer and drops it when that queue (100) is full: a burst that large is
			// beyond what a session reads as single events anyway
			in.Server.SendNotificationToAllClients(channel.Method, map[string]any{"content": n.Content, "meta": n.Meta})
			return nil
		}
		go func() {
			if err := channel.Run(ctx, run); err != nil && ctx.Err() == nil {
				in.Log("chatlog mcp: the channel stopped: " + err.Error())
			}
		}()
	}
	return server.NewStdioServer(in.Server).Listen(ctx, in.Stdin, in.Stdout)
}
