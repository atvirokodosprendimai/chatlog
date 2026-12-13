// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// rolesIn is one read of the role and text notes (docs/system.md): what it resolved, or why it failed.
type rolesIn struct {
	Read   system.ResolveOut
	Failed string // why no notes were read; "" when the read worked
}

// rolesOut is the roles a command goes on with and a line to say on stderr ("" when there is nothing to say).
type rolesOut struct {
	Roles system.Roles
	Said  string
}

// readRoles is a read's roles: a failed read gives every role and text its default and says so; a note the resolver
// could not use is said as a warning.
func readRoles(in rolesIn) rolesOut {
	if in.Failed != "" {
		return rolesOut{Roles: system.Defaults(), Said: "chatlog: the system/ notes were not read (" + in.Failed + "): every role and text reads its default"}
	}
	out := rolesOut{Roles: in.Read.Roles}
	if len(in.Read.Warnings) > 0 {
		out.Said = "chatlog: warning: " + strings.Join(in.Read.Warnings, "; ")
	}
	return out
}

// say writes a rolesOut's line, when it has one, and gives its roles.
func say(w io.Writer, out rolesOut) system.Roles {
	if out.Said != "" {
		fmt.Fprintln(w, out.Said)
	}
	return out.Roles
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// clientRoles reads the roles from the server on the socket, through c, for the current directory's project.
func clientRoles(ctx context.Context, c *api.Client, errw io.Writer) system.Roles {
	cwd, _ := os.Getwd()
	key := project.Resolve(cwd, nil).Key
	c.Own = key // the CLI's own default: a project the store has not seen yet is read, not refused
	res, err := c.SystemRoles(ctx, key)
	return say(errw, readRoles(rolesIn{Read: res, Failed: errText(err)}))
}

// storeRoles reads the roles from a store the command opened itself.
func storeRoles(ctx context.Context, st *store.Store, errw io.Writer) system.Roles {
	res, err := api.System(ctx, st)
	return say(errw, readRoles(rolesIn{Read: res, Failed: errText(err)}))
}

// cliRoles is the roles for a command that needs no store of its own: the server's when one answers on the socket,
// else the data dir's store when it exists, else every default (said on stderr).
func cliRoles(ctx context.Context, cmd *cli.Command) system.Roles {
	errw := cmd.Root().ErrWriter
	if c, err := net.DialTimeout("unix", socketPath(cmd), 200*time.Millisecond); err == nil {
		c.Close()
		return clientRoles(ctx, api.NewClient(socketPath(cmd)), errw)
	}
	db := filepath.Join(dataDir(cmd), "chatlog.db")
	if _, err := os.Stat(db); errors.Is(err, fs.ErrNotExist) {
		return say(errw, readRoles(rolesIn{Failed: "no server answers and " + db + " does not exist"}))
	}
	st, err := store.OpenWith(db, 2*time.Second)
	if err != nil {
		return say(errw, readRoles(rolesIn{Failed: err.Error()}))
	}
	defer st.Close()
	return storeRoles(ctx, st, errw)
}
