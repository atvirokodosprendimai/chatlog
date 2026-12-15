// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"slices"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/attention"
	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/shellwords"
	"github.com/atvirokodosprendimai/chatlog/internal/stopkind"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// The translator: what the shell reads from the sibling packages, mapped into the domain's values.

// syntax is what domain.Parse asks of the kv and of the gate's pattern forms.
var syntax = domain.Syntax{
	ToolRX:        gate.ToolRX,
	InputRX:       gate.InputRX,
	CheckKey:      store.CheckKey,
	GlobalPrefix:  store.GlobalPrefix,
	GlobalProject: store.GlobalProject,
	KVDepth:       store.KVDepth,
}

// kvsOf is the notes under prefix as the domain reads them.
func kvsOf(kvs []store.KV, prefix string) []domain.KV {
	var out []domain.KV
	for _, e := range kvs {
		if strings.HasPrefix(e.Key, prefix) {
			out = append(out, domain.KV{Key: e.Key, Value: e.Value})
		}
	}
	return out
}

// rowsOf is a counter key's rows as the domain counts them.
func rowsOf(rows []store.KV) []domain.CounterRow {
	out := make([]domain.CounterRow, len(rows))
	for i, r := range rows {
		out[i] = domain.CounterRow{Value: r.Value, Time: r.Time, Deleted: r.DeletedAt != nil}
	}
	return out
}

// entriesOf is the first-use registry as the domain reads it.
func entriesOf(kvs []store.KV) []domain.Entry {
	out := make([]domain.Entry, len(kvs))
	for i, kv := range kvs {
		out[i] = domain.Entry{Key: kv.Key, Value: kv.Value, Body: kv.Body}
	}
	return out
}

// commandsOf is the simple commands of a Bash command, as internal/shellwords reads them.
func commandsOf(command string) []domain.Command {
	cmds := shellwords.Commands(shellwords.WordsIn{Command: command}).Commands
	out := make([]domain.Command, len(cmds))
	for i, c := range cmds {
		out[i] = domain.Command{Name: c.Name, Words: c.Words}
	}
	return out
}

// readsWords says whether a note of the event matches command words with an in or a notin.
func readsWords(n Note, event string) bool {
	return n.Event == event && n.Command && (n.In != nil || n.NotIn != nil)
}

// wordsOf is the command words of cmd, read only when a note of the event reads them.
func wordsOf(cmd string, notes []Note, event string) string {
	if cmd == "" || !slices.ContainsFunc(notes, func(n Note) bool { return readsWords(n, event) }) {
		return ""
	}
	return shellwords.Words(shellwords.WordsIn{Command: cmd}).Words
}

// callsOf is the turn's calls as a deny looks back at them: each call's text, description, command, command words (read
// only when a hit's note reads them) and whether it is a recall or a scout by itself.
func callsOf(turn know.Turn, roles system.Roles, hits []Hit) []domain.Call {
	r := gate.ActRecall(roles)
	words := slices.ContainsFunc(hits, func(h Hit) bool { return h.Note.Command && (h.Note.In != nil || h.Note.NotIn != nil) })
	out := make([]domain.Call, len(turn.Uses))
	for i, u := range turn.Uses {
		cmd := know.BashCommand(u.Name, u.Input)
		c := domain.Call{ID: u.ID, Tool: u.Name, Text: know.ToolText(u.Name, u.Input), Description: Description(u.Name, u.Input), Command: cmd,
			Recall: gate.Recalled(gate.RecalledIn{Turn: know.Turn{Uses: []know.Use{u}}, Recall: r.Recall, Scouts: r.Scouts})}
		if words && cmd != "" {
			c.Words = shellwords.Words(shellwords.WordsIn{Command: cmd}).Words
		}
		out[i] = c
	}
	return out
}

// attentionOf is the attention lines and what the answer lacks of them, nil when the lines were not read.
func attentionOf(lines *attention.LinesOut, answer string) *domain.Attention {
	if lines == nil {
		return nil
	}
	return &domain.Attention{Attention: lines.Attention, Neglected: lines.Neglected, Top: len(lines.Top),
		Missing: attention.Check(attention.CheckIn{Answer: answer, Lines: *lines}).Missing}
}

// kindOf is the kind check's verdict as the domain acts on it: nil stays nil (not judged); the reason is kept only when
// the verdict blocks, so a passing answer is a row with count 0.
func kindOf(out *stopkind.Out) *domain.Kind {
	if out == nil {
		return nil
	}
	k := &domain.Kind{Count: out.Count}
	if out.Block {
		k.Reason = out.Reason
	}
	return k
}

// fill is system.Fill as the domain calls it.
func fill(text string, vars map[string]string) string {
	return system.Fill(system.FillIn{Text: text, Vars: vars}).Text
}

// seenHead is transcript.SeenHead as the domain calls it.
func seenHead(text string) string { return transcript.SeenHead(text) }

// seenOf ends a line with its seen count from the transcript port, which it calls at most once, at the first line that
// is not empty; a nil port gives nil: no count at all.
func seenOf(port func() []byte) func(line, marker string) string {
	if port == nil {
		return nil
	}
	var tr []byte
	read := false
	return func(line, marker string) string {
		if !read && line != "" {
			tr, read = port(), true
		}
		return transcript.Seen(transcript.SeenLineIn{Line: line, Marker: marker, Transcript: tr})
	}
}
