// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

//go:build !linux

package channel

// Watch is not there on this system: the channel is off (see ErrUnsupported).
func Watch(WatchIn) (Watcher, error) { return nil, ErrUnsupported }
