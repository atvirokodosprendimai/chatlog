// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"fmt"
	"strings"
)

// A caller's own project is the one it works in by default: its CHATLOG_PROJECT, or the key of its directory. A new
// repository's first write and an agent's own literal name are born there; a project a caller NAMES (a flag, a request
// field, an o_project) must be one the store knows. The door that knows the caller's default marks the request's context
// with it (WithOwn), and ResolveProject accepts an unknown word only when it is that own key.

// ErrUnknownProject is the refusal of a name that is no alias, no key and no path the store knows. It wraps ErrRefused.
var ErrUnknownProject = fmt.Errorf("%w: unknown project", ErrRefused)

// ownCtx marks a context with the caller's own default project.
type ownCtx struct{}

// WithOwn marks ctx as a request whose caller's own default project is key ("" marks nothing).
func WithOwn(ctx context.Context, key string) context.Context {
	if key = strings.TrimSpace(key); key == "" {
		return ctx
	}
	return context.WithValue(ctx, ownCtx{}, key)
}

// ownOf is the own project WithOwn put in ctx, "" when none.
func ownOf(ctx context.Context) string {
	if k, ok := ctx.Value(ownCtx{}).(string); ok {
		return k
	}
	return ""
}
