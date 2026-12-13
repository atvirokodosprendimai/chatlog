// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
)

// kvIncCmd is `chatlog kv inc|dec KEY [N]` (docs/kv-counter.md): one counter step through the server, as kv link; it
// prints the new value alone.
func kvIncCmd(name string) *cli.Command {
	verb := map[string]string{"inc": "add N (default 1, at most %d) to", "dec": "subtract N (default 1, at most %d) from"}[name]
	return &cli.Command{
		Name: name, ArgsUsage: "KEY [N]",
		Usage: fmt.Sprintf(verb+" KEY's integer value in one transaction, an absent key counting from 0; prints the new value",
			api.KVDeltaMax),
		Flags: []cli.Flag{&cli.StringFlag{Name: "project", Usage: projectUsage + "; default: the project of the current directory"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			args := cmd.Args().Slice()
			if len(args) < 1 || len(args) > 2 {
				return fmt.Errorf("chatlog kv %s KEY [N]: %d argument(s) given", name, len(args))
			}
			n := "1"
			if len(args) == 2 {
				n = args[1]
			}
			step := map[string]json.Number{args[0]: json.Number(n)}
			req := api.KVWriteRequest{Inc: step}
			if name == "dec" {
				req = api.KVWriteRequest{Dec: step}
			}
			if _, err := api.KVDeltas(req.Inc, req.Dec); err != nil {
				return err
			}
			if err := cliProject(cmd, &req.Project, &req.Cwd); err != nil {
				return err
			}
			ans, err := api.NewClient(socketPath(cmd)).KVWrite(ctx, req)
			if err != nil {
				return err
			}
			v, ok := ans.Counters[args[0]]
			if !ok {
				return fmt.Errorf("the answer names no counter for %q: the chatlog server is older than this client, restart it with the new binary", args[0])
			}
			_, err = fmt.Fprintln(cmd.Root().Writer, v)
			return err
		},
	}
}

// kvGetCmd is `chatlog kv get PATH...`: a key's integer value, or a prefix (ending in /) as the sum under it. One path
// prints the number alone, several PATH<TAB>N lines in the order given.
func kvGetCmd() *cli.Command {
	return &cli.Command{
		Name: "get", ArgsUsage: "PATH...",
		Usage: "print a counter: a key's integer value (0 when absent), or a prefix ending in / as the sum under it; several paths: PATH<TAB>N lines",
		Flags: []cli.Flag{&cli.StringFlag{Name: "project", Usage: projectUsage + "; default: the project of the current directory"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			paths := cmd.Args().Slice()
			if len(paths) == 0 {
				return fmt.Errorf("chatlog kv get PATH...: name a key or a prefix ending in /")
			}
			req := api.KVReadRequest{Prefixes: paths, Sums: true, KeysOnly: true}
			if err := cliProject(cmd, &req.Project, &req.Cwd); err != nil {
				return err
			}
			ans, err := api.NewClient(socketPath(cmd)).KVReadSums(ctx, req)
			if err != nil {
				return err
			}
			var b strings.Builder
			for _, p := range paths {
				of, ok := ans.Sums[p]
				if !ok {
					return fmt.Errorf("the answer names no sum for %q: the chatlog server is older than this client, restart it with the new binary", p)
				}
				if len(paths) == 1 {
					fmt.Fprintln(&b, of.Total)
				} else {
					fmt.Fprintf(&b, "%s\t%d\n", p, of.Total)
				}
			}
			_, err = fmt.Fprint(cmd.Root().Writer, b.String())
			return err
		},
	}
}

// cliProject fills a request's project from --project (projectFlag) and its cwd from the current directory, always:
// with no --project the cwd names the project; with one, the cwd is where a workspace-relative path in it is read from
// (the server records the cwd's root only when the named project is the cwd's own). A directory that cannot be read
// fails a request that names no project; one that names a project goes without a cwd (an absolute path, an alias or a
// key still resolves).
func cliProject(cmd *cli.Command, project, cwd *string) error {
	*project = projectFlag(cmd)
	wd, err := os.Getwd()
	if err != nil && *project == "" {
		return err
	}
	*cwd = wd
	return nil
}
