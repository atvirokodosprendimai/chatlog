// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/hook"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// gatesInForce says which gates and hook notes (the hooks role's gate/ and on/) this directory's project has on, and
// which of their notes do not read.
func gatesInForce(ctx context.Context, cmd *cli.Command) (string, error) {
	st, err := openStore(cmd, 5*time.Second)
	if err != nil {
		return "", err
	}
	defer st.Close()
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("the working directory cannot be read (%v): its project's gates are not known", err)
	}
	hooks := storeRoles(ctx, st, cmd.Root().ErrWriter).Prefix("hooks")
	gatePrefix, onPrefix := hooks+"gate/", hooks+"on/"
	key := project.Resolve(cwd, st).Key
	kvs, err := st.KVRead(store.WithOwn(ctx, key), key, nil, []string{gatePrefix, onPrefix}, time.Time{})
	if err != nil {
		return "", err
	}
	p, on := gate.Parse(gate.ParseIn{KVs: kvs}), hookon.Parse(hookon.ParseIn{KVs: kvs})
	if len(p.Bad) > 0 {
		return "", fmt.Errorf("gate notes that do not read (their gate stays off): %s", strings.Join(p.Bad, " "))
	}
	if len(on.Bad) > 0 {
		return "", fmt.Errorf("hook notes that do not read (the note stays off): %s", strings.Join(on.Bad, " "))
	}
	names := p.Gates.On()
	for _, n := range on.Notes {
		names = append(names, onPrefix+n.Event+"/"+n.Name)
	}
	if len(names) > 0 {
		return "on: " + strings.Join(names, " "), nil
	}
	return fmt.Sprintf("none on (%s<name> = on turns one on: %s)", gatePrefix, strings.Join(gate.Names, " ")), nil
}

// wakeSection says what wake.json asks of a dump, and whether each command can run.
func wakeSection(w config.Wake) (string, error) {
	if len(w.Commands) == 0 && w.ChatBytes == 0 && w.MaxBytes == 0 {
		return "none: a dump is the wake list alone", nil
	}
	var bad []string
	for _, c := range w.Commands {
		if _, err := exec.LookPath(c.Argv[0]); err != nil {
			bad = append(bad, fmt.Sprintf("%s: %s is not found", c.Name, c.Argv[0]))
		}
		if fi, err := os.Stat(c.Dir); c.Dir != "" && (err != nil || !fi.IsDir()) {
			bad = append(bad, fmt.Sprintf("%s: dir %s is not a directory", c.Name, c.Dir))
		}
	}
	if len(bad) > 0 {
		return "", fmt.Errorf("a dump will carry these as FAILED: %s", strings.Join(bad, "; "))
	}
	return fmt.Sprintf("%d command(s), chat %d bytes, cap %d bytes", len(w.Commands), w.ChatBytes, w.MaxBytes), nil
}

// gatesFire turns the act and recall gates on in a throwaway data dir and runs the hooks on synthetic calls: with act's
// autorecall on (its default) a change with no recall passes with the act gate's memory line and one after a recall
// passes with no line; with autorecall off the change with no recall is refused; a question answered without a recall
// blocks the stop once.
func gatesFire(ctx context.Context, exe string) (string, error) {
	tmp, err := os.MkdirTemp("", "chatlog-doctor-gates-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	write := func(set map[string]string) error {
		st, err := store.Open(filepath.Join(tmp, "chatlog.db"))
		if err != nil {
			return err
		}
		_, err = st.KVWrite(ctx, store.GlobalProject, set, nil)
		return errors.Join(err, st.Close())
	}
	gates := system.Defaults().Prefix("hooks") + "gate/" // a throwaway store holds no role note: every role reads its default
	if err := write(map[string]string{gates + gate.Act: "on", gates + gate.Recall: "on"}); err != nil {
		return "", err
	}
	user := `{"type":"user","message":{"role":"user","content":"what does the check say?"}}`
	recall := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t0","name":"mcp__chatlog__kv_search","input":{"query":"check"}}]}}`
	plain, recalled := filepath.Join(tmp, "plain.jsonl"), filepath.Join(tmp, "recalled.jsonl")
	if err := os.WriteFile(plain, []byte(user+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := os.WriteFile(recalled, []byte(user+"\n"+recall+"\n"), 0o600); err != nil {
		return "", err
	}
	run := func(event, js string) (string, error) {
		c := exec.CommandContext(ctx, exe, "--data-dir", tmp, "hook", event)
		c.Stdin = strings.NewReader(js)
		c.Env = append(os.Environ(), "CHATLOG_CONFIG="+filepath.Join(tmp, "none.json"))
		out, err := c.Output()
		return string(out), err
	}
	edit := func(tr string) string {
		return fmt.Sprintf(`{"session_id":"doctor","cwd":"/doctor","tool_name":"Edit","tool_use_id":"t1","tool_input":{"file_path":"x"},"transcript_path":%q}`, tr)
	}
	memory := `"additionalContext":"` + hook.ActRecallLine
	for _, c := range []struct {
		notes                map[string]string // written before the call
		event, in, want, not string
	}{
		{nil, "PreToolUse", edit(plain), memory, "deny"},
		{nil, "PreToolUse", edit(recalled), "", "deny"},
		{nil, "PreToolUse", edit(recalled), "", hook.ActRecallLine},
		{map[string]string{gates + gate.Act + "/autorecall": "off"}, "PreToolUse", edit(plain), `"permissionDecision":"deny"`, ""},
		{nil, "PreToolUse", edit(recalled), "", "deny"},
		{nil, "Stop", fmt.Sprintf(`{"session_id":"doctor","cwd":"/doctor","transcript_path":%q}`, plain), `"decision":"block"`, ""},
		{nil, "Stop", fmt.Sprintf(`{"session_id":"doctor","cwd":"/doctor","transcript_path":%q,"stop_hook_active":true}`, plain), "", "block"},
	} {
		if c.notes != nil {
			if err := write(c.notes); err != nil {
				return "", err
			}
		}
		out, err := run(c.event, c.in)
		if err != nil {
			return "", fmt.Errorf("%s exited with %v", c.event, err)
		}
		if c.want != "" && !strings.Contains(out, c.want) || c.not != "" && strings.Contains(out, c.not) {
			return "", fmt.Errorf("%s answered %q (want %q, not %q)", c.event, out, c.want, c.not)
		}
	}
	return "a change before a recall passes with the act gate's memory line (autorecall on) or is refused (off), after one passes; a question with no recall blocks the stop once", nil
}
