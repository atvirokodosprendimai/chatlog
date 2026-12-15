// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"errors"
	"fmt"

	"github.com/atvirokodosprendimai/chatlog/internal/store/domain"
)

// The translator between the store's kv types and the domain's: the shell builds a domain In from what it read, calls the
// T and maps the Out back. A struct of the same fields converts as it is; a refusal text becomes an ErrRefused error.

// kvLinksIn maps links to the domain's.
func kvLinksIn(ls []Link) []domain.KvLink {
	if len(ls) == 0 {
		return nil
	}
	out := make([]domain.KvLink, len(ls))
	for i, l := range ls {
		out[i] = domain.KvLink(l)
	}
	return out
}

// kvLinksOut maps links back from the domain's.
func kvLinksOut(ls []domain.KvLink) []Link {
	if len(ls) == 0 {
		return nil
	}
	out := make([]Link, len(ls))
	for i, l := range ls {
		out[i] = Link(l)
	}
	return out
}

// refusalOf is the error of a refused write plan: each reason one refusal, joined when the plan said two refusals of one
// key, with prefix and ": " in front when it gave one (inc, if_absent, if_value).
func refusalOf(reasons []string, prefix string, joined bool) error {
	errs := make([]error, len(reasons))
	for i, r := range reasons {
		errs[i] = refuse("%s", r)
	}
	err := errs[0]
	if joined {
		err = errors.Join(errs...)
	}
	if prefix != "" {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	return err
}

// loopsOut maps the domain's loops back.
func loopsOut(o domain.KvLoopsOut) LoopsOut {
	var out LoopsOut
	for _, l := range o.Refused {
		out.Refused = append(out.Refused, Loop{Link: Link(l.Link), Index: l.Index, Path: l.Path})
	}
	return out
}
