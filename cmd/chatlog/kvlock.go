// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/kvlock"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// kvLockCmd is `chatlog kv lock|unlock PREFIX [--project P]` (docs/kv-lock.md section 3): it writes or deletes the lock
// note through the server, as kv inc does, so the server stays the one writer of kv. The MCP tool kv_write refuses both.
func kvLockCmd(name string) *cli.Command {
	usage := map[string]string{
		"lock":   "make PREFIX append-only (a del under it is refused, set, inc and dec pass): writes global/lock/<p> = append, with --project lock/<p> in that project only",
		"unlock": "remove the lock on PREFIX: deletes its note global/lock/<p> (with --project lock/<p>); the history keeps it",
	}[name]
	return &cli.Command{
		Name: name, ArgsUsage: "PREFIX", Usage: usage,
		Description: "PREFIX is a or a/ (one trailing / is dropped). A lock key holds only \"append\"; the MCP tool\n" +
			"kv_write never removes a lock or sets one to another value: this command is the way. docs/kv-lock.md has the rules.",
		Flags: []cli.Flag{&cli.StringFlag{Name: "project", Usage: "lock in this project only (lock/<p>): " + projectUsage + "; default: a global note, written from the project of the current directory"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			args := cmd.Args().Slice()
			if len(args) != 1 {
				return fmt.Errorf("chatlog kv %s PREFIX [--project P]: %d argument(s) given", name, len(args))
			}
			key, err := kvlock.Key(args[0], projectFlag(cmd) != "")
			if err != nil {
				return err
			}
			p := strings.TrimSuffix(args[0], "/")
			var base api.KVWriteRequest
			if err := cliProject(cmd, &base.Project, &base.Cwd); err != nil {
				return err
			}
			c := api.NewClient(socketPath(cmd))
			var line string
			if name == "lock" {
				line, err = lock(ctx, c, base, p, key)
			} else {
				line, err = unlock(ctx, c, base, p, key)
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.Root().Writer, line)
			return err
		},
	}
}

// conditionFailed says an error is the store's refusal of an if_absent or if_value condition, as it reads over the socket.
func conditionFailed(err error) bool {
	return err != nil && strings.Contains(err.Error(), store.ErrCondition.Error())
}

// lock writes key = append unless it is live; a live "append" is already the lock, any other live value is replaced
// under the condition that it still holds.
func lock(ctx context.Context, c *api.Client, base api.KVWriteRequest, p, key string) (string, error) {
	done := "locked " + p + ": " + key + " = " + kvlock.Value
	req := base
	req.Set, req.IfAbsent = map[string]string{key: kvlock.Value}, []string{key}
	_, err := c.KVWrite(ctx, req)
	if !conditionFailed(err) {
		return done, err
	}
	vals, rerr := lockValues(ctx, c, base, key)
	switch {
	case rerr != nil:
		return "", errors.Join(err, rerr)
	case len(vals) == 0: // the note was deleted between the write and the read: the first write once more
		if _, err := c.KVWrite(ctx, req); err != nil {
			return "", err
		}
		return done, nil
	case allAppend(vals):
		return p + " is already locked (" + key + ")", nil
	case len(vals) > 1:
		return "", err
	}
	req.IfAbsent, req.IfValue = nil, map[string]string{key: vals[0]}
	if _, err := c.KVWrite(ctx, req); err != nil {
		return "", err
	}
	return done, nil
}

// allAppend says every value is the lock value.
func allAppend(vals []string) bool {
	for _, v := range vals {
		if v != kvlock.Value {
			return false
		}
	}
	return true
}

// lockValues reads the live values of key in the scope a write of it lands in: for a global key the global row, for a
// project's key that project's rows (a read also returns the global row of the same name, left out here, and the rows
// of a project it uses, which the caller cannot tell apart, so more than one value is an answer it does not guess at).
func lockValues(ctx context.Context, c *api.Client, base api.KVWriteRequest, key string) ([]string, error) {
	kvs, err := c.KVRead(ctx, api.KVReadRequest{Project: base.Project, Cwd: base.Cwd, Keys: []string{key}})
	if err != nil {
		return nil, err
	}
	_, isGlobal, _ := kvlock.PrefixOf(key)
	var out []string
	for _, kv := range kvs {
		if (kv.Project == store.GlobalProject) == isGlobal {
			out = append(out, kv.Value)
		}
	}
	return out, nil
}

// unlock deletes key under the condition that it holds "append"; any other refusal (a live child of the lock note) is
// the store's, returned as it is.
func unlock(ctx context.Context, c *api.Client, base api.KVWriteRequest, p, key string) (string, error) {
	req := base
	req.Del, req.IfValue = []string{key}, map[string]string{key: kvlock.Value}
	if _, err := c.KVWrite(ctx, req); conditionFailed(err) {
		return "", errors.New(p + " is not locked: no " + key + " = " + kvlock.Value)
	} else if err != nil {
		return "", err
	}
	return "unlocked " + p + " (" + key + " deleted; its history stays)", nil
}
