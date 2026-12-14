// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import "time"

// Constructors for the domain's values the tests write many of: the types live in another package, where an unkeyed
// literal is not allowed.

func fnd(key string, score float64, head string) Found {
	return Found{Key: key, Score: score, Head: head}
}

func sol(key, head string) Solution { return Solution{Key: key, Head: head} }

func rd(key string, w time.Duration) Read { return Read{Key: key, Window: w} }

func fired(event, name, action, hash string, count int64) Fired {
	return Fired{Event: event, Name: name, Action: action, Hash: hash, Count: count}
}
