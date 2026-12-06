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
	"github.com/atvirokodosprendimai/chatlog/internal/project"
)

// ChannelIn turns the Claude Code channel on and says where the push events are and which prefixes this session wants.
type ChannelIn struct {
	On         bool
	EventsPath string
	Prefixes   []string
}

// ServeIn is what the stdio MCP server is started with.
type ServeIn struct {
	Client  *api.Client
	Version string
	Channel ChannelIn
}

// Serve runs until stdin closes, SIGTERM or SIGINT. With the channel on, the session's own project's and the global
// queue pushes under the wanted prefixes are sent to Claude Code as notifications/claude/channel events.
func Serve(in ServeIn) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	cwd, _ := os.Getwd()
	here := project.Resolve(cwd, nil) // the one resolver: chat_tail's default, every kv call's, and the channel's filter
	st := stdioIn{Server: newServerFor(in.Client, in.Version, here), Stdin: os.Stdin, Stdout: os.Stdout,
		Log: func(s string) { fmt.Fprintln(os.Stderr, s) }}
	if in.Channel.On {
		// the watcher is made before the emitter takes the file's length, so nothing appended in between is missed
		w, err := channel.Watch(channel.WatchIn{Ctx: ctx, Path: in.Channel.EventsPath})
		if err != nil {
			st.Log("chatlog mcp: the channel is off: " + err.Error())
		} else {
			st.Channel = &channel.RunIn{File: channel.OSFile{Path: in.Channel.EventsPath}, Watch: w,
				Filter: channel.Filter{Projects: []string{here.Key}, Prefixes: in.Channel.Prefixes},
				Projects: func(ctx context.Context) ([]string, error) {
					out, err := in.Client.Project(ctx, api.ProjectIn{Name: here.Key})
					return []string{out.Key}, err
				}}
		}
	}
	return serve(ctx, st)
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
