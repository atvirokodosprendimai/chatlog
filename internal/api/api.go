// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package api is the socket: HTTP over a unix socket between `chatlog server` and everything that asks it. Standard library only.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/knowpush"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// GetDefault is how many bytes of an exchange one chat_get returns.
const GetDefault = 30000

// TailDefault and TailMax bound the bytes of exchange text one chat_tail returns.
const (
	TailDefault = 30000
	TailMax     = 200000
)

// Every kv request names the project it acts for (an alias, a short sha, a key; the MCP server sends its own): the
// project's notes and the global ones; "*" reads every project, never writes. A request that names none is refused, so a
// client from before projects fails loudly instead of writing into the wrong one.

// KVReadRequest names keys and prefixes; At, RFC3339, reads the notes as they stood then. LinkedTo adds the keys linked
// to that object; Follow is a depth 0..store.KVWalkMaxDepth: 1 lists each key's edges out and in, one hop, and 2 or more
// also walks the edges that far and answers a KVReadWalk.
type KVReadRequest struct {
	Project  string   `json:"project"`
	Cwd      string   `json:"cwd,omitempty"` // the caller\'s directory, read as the CLI reads it when Project is empty
	Keys     []string `json:"keys,omitempty"`
	Prefixes []string `json:"prefixes,omitempty"`
	At       string   `json:"at,omitempty"`
	LinkedTo string   `json:"linked_to,omitempty"`
	// LinkedToProject names the project LinkedTo lives in, for links that named it (o_project); absent: this scope's, as before.
	LinkedToProject string `json:"linked_to_project,omitempty"`
	Follow          int    `json:"follow,omitempty"`
	Stale           int    `json:"stale,omitempty"` // 1 returns only the keys that are stale
	// WithDeleted also returns the deleted keys, each with its last value and deleted_at.
	WithDeleted bool `json:"with_deleted,omitempty"`
	// Full also returns each note's body, the long text kept with its head; without it a note has has_body and no body.
	Full bool `json:"full,omitempty"`
	// KeysOnly returns each key without its value: key, time, age, bytes, stale.
	KeysOnly bool `json:"keys_only,omitempty"`
	// ChangedSince keeps only the keys whose last row, a write or a delete, is at or after it: RFC3339 or a span back from now.
	ChangedSince string `json:"changed_since,omitempty"`
	// Inverse also names each in-edge as read from the key's own side (supersedes as superseded_by); a walk always does.
	Inverse bool `json:"inverse,omitempty"`
	// Context ranks a walk's reached keys by how well each fits it (search.KVRank): each gets a score, the answer says what
	// ranked (ranked_by). Rerank also asks the reranker and needs Context. Limit cuts the ranked list (0: search.KVRankLimit);
	// without Context it caps the plain answer: the first Limit keys in key order (KVReadPage), or in a walk the first Limit
	// reached keys in the walk's order, and the answer says truncated and total, so a cut is never silent.
	Context string `json:"context,omitempty"`
	Rerank  bool   `json:"rerank,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	// Sums also answers, per prefix, the sum of the counters under it (store.KVSum; a path without a trailing / is one
	// key): the plain read becomes {keys, sums}, a page or a walk carries sums beside its fields.
	Sums bool `json:"sums,omitempty"`
	// Uses also reads the projects the project's own note store.UsesKey names, read-only, each row marked with its
	// project, and the answer names them (kvuses.go). Off: the project's and the global notes only, as before.
	Uses bool `json:"uses,omitempty"`
}

// The shapes a kv_read answers, by its request (Shape): the walk {keys, reached} (KVReadWalk), the page {keys, truncated,
// total} (KVReadPage), the keys with their sums {keys, sums} (KVReadSums), or the plain array of keys.
const (
	ShapeWalk  = "walk"
	ShapePage  = "page"
	ShapeSums  = "sums"
	ShapePlain = "plain"
)

// Shape names the answer a request gets: a walk when Follow is 2 or more, else a page when Limit is not 0 (a negative
// one is refused by the read), else {keys, sums} when Sums, else the plain array. The server, the MCP tool and the
// client all route by it.
func (r KVReadRequest) Shape() string {
	switch {
	case r.Follow >= 2:
		return ShapeWalk
	case r.Limit != 0:
		return ShapePage
	case r.Sums:
		return ShapeSums
	}
	return ShapePlain
}

// readsWith refuses a request whose answer is not the shape a client method reads, naming the method that reads it.
func readsWith(r KVReadRequest, want string) error {
	switch got := r.Shape(); {
	case got == want:
		return nil
	case got == ShapeWalk:
		return fmt.Errorf("%w: follow %d answers {keys, reached}: read it with KVReadWalk", store.ErrRefused, r.Follow)
	case got == ShapePage:
		return fmt.Errorf("%w: limit %d answers {keys, truncated, total}: read it with KVReadPage", store.ErrRefused, r.Limit)
	case got == ShapeSums:
		return fmt.Errorf("%w: sums answers {keys, sums}: read it with KVReadSums", store.ErrRefused)
	}
	return fmt.Errorf("%w: no limit answers the plain array: read it with KVRead", store.ErrRefused)
}

// KVWriteRequest sets and deletes keys in one transaction.
type KVWriteRequest struct {
	Project string            `json:"project"`
	Cwd     string            `json:"cwd,omitempty"` // the caller\'s directory, read as the CLI reads it when Project is empty
	Set     map[string]string `json:"set,omitempty"`
	Del     []string          `json:"del,omitempty"`
	// Expires names, for some keys of Set, when the note goes old: a span from now (12h, 7d) or an RFC3339 time.
	Expires map[string]string `json:"expires,omitempty"`
	// IfAbsent and IfValue are conditions checked in the same transaction, on each key in the scope it would be written
	// to: the write is refused, whole, unless every IfAbsent key has no live value and every IfValue key holds exactly its value.
	IfAbsent []string          `json:"if_absent,omitempty"`
	IfValue  map[string]string `json:"if_value,omitempty"`
	// Body is, for some keys of Set, a long text kept with the key's head (the Set value): at most store.KVBodyMax bytes.
	Body map[string]string `json:"body,omitempty"`
	// Inc and Dec add or subtract N (a JSON number or a numeric string, 1..KVDeltaMax) to each key's integer value, read
	// and written in the same transaction (docs/kv-counter.md); the answer's counters name the new values.
	Inc map[string]json.Number `json:"inc,omitempty"`
	Dec map[string]json.Number `json:"dec,omitempty"`
}

// KVLinkRequest adds and deletes links in one transaction.
type KVLinkRequest struct {
	Project string       `json:"project"`
	Cwd     string       `json:"cwd,omitempty"` // the caller\'s directory, read as the CLI reads it when Project is empty
	Add     []store.Link `json:"add,omitempty"`
	Del     []store.Link `json:"del,omitempty"`
}

// KVLinkResponse says how many links were added and deleted, and Stated how many of the added carried a by: a server
// from before by leaves it out, so a client that sent a by can tell its by was dropped. Deleted counts only the edges a
// delete really ended; NotFound names the deletes that found no live edge in their scope (held_in says global when the
// global notes hold it), and no tombstone is written for those.
type KVLinkResponse struct {
	Added    int                `json:"added"`
	Deleted  int                `json:"deleted"`
	NotFound []store.KVLinkMiss `json:"not_found,omitempty"`
	Stated   int                `json:"stated,omitempty"`
	Warnings []string           `json:"warnings,omitempty"`
}

// KVWriteResponse says how many keys were written and which values are past the soft limit; Counters, only when the
// write had inc or dec, each counter's new value.
type KVWriteResponse struct {
	Written  int              `json:"written"`
	Warnings []string         `json:"warnings,omitempty"`
	Counters map[string]int64 `json:"counters,omitempty"`
	// Near names, when the switch note (the hooks prefix + rel) is on, each written note under the role knowledge with its
	// nearest notes, one line a key ("note/b near: note/a draft/c - link what applies"; package rel), so the writer links
	// what applies.
	Near []string `json:"near,omitempty"`
}

// KVSearchRequest finds notes by meaning, or with Mode "fts" by their words; Prefix narrows to a subtree of keys.
type KVSearchRequest struct {
	Project string `json:"project"`
	Cwd     string `json:"cwd,omitempty"` // the caller\'s directory, read as the CLI reads it when Project is empty
	Query   string `json:"query"`
	Prefix  string `json:"prefix,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	// WithDeleted also finds deleted notes, at the value they had.
	WithDeleted bool `json:"with_deleted,omitempty"`
	// Mode is KVModeSemantic (the default, "" too: by meaning, through the embedder) or KVModeFTS (by words, in the
	// full-text index: milliseconds, no embedder). A server from before Mode ignores it and searches by meaning.
	Mode string `json:"mode,omitempty"`
	// Uses also searches the projects the project uses (KVReadRequest.Uses); their notes fill what the project's leave.
	Uses bool `json:"uses,omitempty"`
	// Queries are other phrasings of the same question: each is searched as Query is and the hits are joined by note at
	// the best score, then cut to Limit (docs/kv-cas.md section 6). Empty: Query alone, the answer as before. A server
	// from before Queries ignores it and answers Query alone.
	Queries []string `json:"queries,omitempty"`
}

// The modes of a kv search.
const (
	KVModeSemantic = "semantic"
	KVModeFTS      = "fts"
)

// Info is what a client may ask before it relies on a feature: the kv search modes and the Hermes files this server reads.
// A server from before /info answers 404: a client then assumes semantic kv search only and no Hermes ingest.
type Info struct {
	KVSearchModes []string `json:"kv_search_modes"`
	Hermes        []string `json:"hermes"`   // absolute paths of the Hermes state.db files the server ingests
	KVQueue       bool     `json:"kv_queue"` // POST /kv/queue is served; absent (false) from an older server
}

// ArchiveRequest archives a row or, with archived false, restores it: that row only, and a why that says what was checked.
type ArchiveRequest struct {
	ID       int64  `json:"id"`
	Archived bool   `json:"archived"`
	Why      string `json:"why,omitempty"`
}

// Tail is one page of a project's latest exchanges; Next is the before of the page behind it, absent at the start.
type Tail struct {
	Items []store.Tailed `json:"items"`
	Next  int64          `json:"next_before,omitempty"`
}

// Status adds the vector count and the server's own clock to the store's numbers.
type Status struct {
	store.Status
	Vectors      int     `json:"vectors"`
	EmbedPerMin  float64 `json:"embeds_per_minute_since_start"`
	UptimeSecond int64   `json:"uptime_seconds"`
}

// Page is a bounded part of one whole exchange.
type Page struct {
	store.Row
	Text       string `json:"text"`
	TotalBytes int    `json:"total_bytes"`
	Offset     int    `json:"offset"`
	NextOffset int    `json:"next_offset,omitempty"` // absent when this is the end
}

// Handler serves the socket.
func Handler(svc *search.Service, status func(context.Context) (Status, error)) http.Handler {
	return Serve(ServeIn{Svc: svc, Status: status})
}

// ServeIn is what the socket serves: the search service, the status, and the Hermes files read (nil: none).
type ServeIn struct {
	Svc    *search.Service
	Status func(context.Context) (Status, error)
	Hermes func() []string
	// Notify takes one event per kv_queue push and one per new piece of global knowledge a kv write or link makes
	// (package knowpush); nil: none is sent. The server passes a kvq.FileNotifier.
	Notify kvq.Notifier
	// FromCwd names the project of a request's cwd with the store as its root cache, so the root is recorded even when
	// the request names its project (store/projectpath_words.md); nil: project.FromCwd. A test passes a fake.
	FromCwd func(cwd string, c project.Cache) project.ID
	// Hook runs one hook event forwarded to POST /hook (HookPath) on the server's own store and answers what the hook
	// prints; nil: /hook answers 404, so a client sees a server without it as one from before it and handles the event
	// itself (cmd/chatlog/hooksock_words.md).
	Hook func(ctx context.Context, r HookRequest) (HookAnswer, error)
}

// pushKnowledge sends a knowledge event for each candidate (global keys as stored whose value changed, and the subjects
// of new links that knowpush.LinkCandidates takes) that package knowpush classifies as knowledge, under the roles read
// from the store once per call. The write is already committed: a failure is a warning in the answer, never the
// write's error.
func pushKnowledge(ctx context.Context, st *store.Store, notify kvq.Notifier, keys []string, links []knowpush.NewLink) []string {
	if notify == nil || len(keys) == 0 && len(links) == 0 {
		return nil
	}
	roles, err := st.Roles(ctx)
	if err != nil {
		return []string{"written; the knowledge event was not sent: the roles not read: " + err.Error()}
	}
	keys = append(keys, knowpush.LinkCandidates(roles, links)...)
	if len(keys) == 0 {
		return nil
	}
	events, err := knowpush.Collect(ctx, knowpush.CollectIn{Store: st, Roles: roles, Keys: keys, At: time.Now().UTC()})
	if err != nil {
		return []string{"written; the knowledge event was not sent: " + err.Error()}
	}
	var warn []string
	for _, e := range events {
		if err := notify.Notify(e); err != nil {
			warn = append(warn, "written; the knowledge event of "+e.Key+" was not sent: "+err.Error())
		}
	}
	return warn
}

// Serve is Handler with every part named.
func Serve(in ServeIn) http.Handler {
	svc, status := in.Svc, in.Status
	fromCwd := in.FromCwd
	if fromCwd == nil {
		fromCwd = project.FromCwd
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, r *http.Request) {
		info := Info{KVSearchModes: []string{KVModeSemantic, KVModeFTS}, Hermes: []string{}, KVQueue: true}
		if in.Hermes != nil {
			info.Hermes = append(info.Hermes, in.Hermes()...)
		}
		reply(w, info, nil)
	})
	mux.HandleFunc("POST /search", func(w http.ResponseWriter, r *http.Request) {
		var req search.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		resp, err := svc.Search(r.Context(), req)
		reply(w, resp, err)
	})
	mux.HandleFunc("GET /get", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if err != nil {
			http.Error(w, "id: "+err.Error(), http.StatusBadRequest)
			return
		}
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		row, err := svc.Store.Get(r.Context(), id)
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, Paginate(row, offset, pageLen(q.Get("length"))), nil)
	})
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		st, err := status(r.Context())
		reply(w, st, err)
	})
	mux.HandleFunc("GET /project", func(w http.ResponseWriter, r *http.Request) {
		// a name (an alias, a short or whole sha) as the store resolves it: the key the push events name, so a reader of
		// the events file started under an alias keeps to its own project. With root, the name is the key the caller
		// resolved for that root without the store, and the root cache's key for it wins (project.Settle): the key the
		// hooks and the CLI use in that directory.
		q := r.URL.Query()
		name := q.Get("name")
		if root := q.Get("root"); root != "" {
			// a cached key is the answer as it stands: no alias lookup (the CLI takes it as it is) and no store read
			// that could fail and leave the caller with git's key
			if id := project.Settle(project.ID{Key: name, Root: root}, readOnlyRoots{svc.Store}); id.Key != name {
				reply(w, ProjectOut{Key: id.Key}, nil)
				return
			}
		}
		key, err := svc.Store.ResolveProject(r.Context(), name)
		reply(w, ProjectOut{Key: key}, err)
	})
	mux.HandleFunc("POST /kv/read", func(w http.ResponseWriter, r *http.Request) {
		var req KVReadRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var at time.Time
		if req.At != "" {
			var err error
			if at, err = time.Parse(time.RFC3339, req.At); err != nil {
				http.Error(w, "at: "+err.Error(), http.StatusBadRequest)
				return
			}
		}
		ctx, p := requestProject(r.Context(), fromCwd, svc.Store, req.Project, req.Cwd)
		r, req.Project = r.WithContext(ctx), p
		switch req.Shape() {
		case ShapeWalk:
			walk, err := kvReadWalk(r.Context(), svc, req, at)
			if err == nil {
				walk.Sums, err = kvSums(r.Context(), svc.Store, req, at)
			}
			if err == nil {
				walk.Uses, walk.UsesUnknown, err = kvUses(r.Context(), svc.Store, req.Project, readsUses(req))
			}
			reply(w, walk, err)
		case ShapePage:
			page, err := kvReadPage(r.Context(), svc.Store, req, at)
			if err == nil {
				page.Sums, err = kvSums(r.Context(), svc.Store, req, at)
			}
			if err == nil {
				page.Uses, page.UsesUnknown, err = kvUses(r.Context(), svc.Store, req.Project, readsUses(req))
			}
			reply(w, page, err)
		case ShapeSums:
			kv, err := kvRead(r.Context(), svc.Store, req, at)
			out := KVReadSums{Keys: kv}
			if err == nil {
				out.Sums, err = kvSums(r.Context(), svc.Store, req, at)
			}
			if err == nil {
				out.Uses, out.UsesUnknown, err = kvUses(r.Context(), svc.Store, req.Project, readsUses(req))
			}
			reply(w, out, err)
		default:
			kv, err := kvRead(r.Context(), svc.Store, req, at)
			replyUses(r.Context(), w, svc.Store, req.Project, readsUses(req), kv, err)
		}
	})
	mux.HandleFunc("POST /kv/write", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, kvWriteMax))
		var req KVWriteRequest
		if err == nil {
			err = json.Unmarshal(body, &req)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// A field this server does not know was ignored before; the two-release rule: warn now, refuse later. Anything
		// that could be a guard is the exception: a guard is new, and dropping one turns a claim into a plain write.
		var warn []string
		for _, f := range unknownFields(body, req) {
			if looksLikeGuard(f) {
				http.Error(w, fmt.Sprintf("unknown condition %q: nothing written (if_absent, if_value)", f), http.StatusBadRequest)
				return
			}
			warn = append(warn, fmt.Sprintf("field %q is not known to this server and was ignored; a later release refuses it", f))
		}
		inc, err := KVDeltas(req.Inc, req.Dec)
		if err != nil {
			reply(w, nil, err)
			return
		}
		ctx, p := requestProject(r.Context(), fromCwd, svc.Store, req.Project, req.Cwd)
		r = r.WithContext(ctx)
		res, err := svc.Store.KVWriteOut(r.Context(), store.KVPlan{Project: p,
			Set: req.Set, Del: req.Del, Expires: req.Expires, IfAbsent: req.IfAbsent, IfValue: req.IfValue, Body: req.Body, Inc: inc})
		warn = append(warn, res.Warnings...)
		var near []string
		if err == nil {
			var keys []string
			for _, c := range res.Changed {
				if c.Global {
					keys = append(keys, c.Stored)
				}
			}
			// the write is committed: a client gone now must not drop the events
			warn = append(warn, pushKnowledge(context.WithoutCancel(r.Context()), svc.Store, in.Notify, keys, nil)...)
			near = kvNear(kvNearIn{Parent: r.Context(), Svc: svc, Project: p, Changed: res.Changed, Set: req.Set})
		}
		reply(w, KVWriteResponse{Written: len(req.Set) + len(req.Del) + len(inc), Warnings: warn, Counters: res.Counters, Near: near}, err)
	})
	mux.HandleFunc("POST /kv/link", func(w http.ResponseWriter, r *http.Request) {
		var req KVLinkRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ctx, p := requestProject(r.Context(), fromCwd, svc.Store, req.Project, req.Cwd)
		r = r.WithContext(ctx)
		res, err := svc.Store.KVLinkOut(r.Context(), p, req.Add, req.Del)
		var warn []string
		if err == nil {
			var fresh []knowpush.NewLink
			for _, l := range res.New {
				fresh = append(fresh, knowpush.NewLink{Global: l.Global, P: l.P, S: l.Stored, O: l.O, OProject: l.OProject})
			}
			warn = pushKnowledge(context.WithoutCancel(r.Context()), svc.Store, in.Notify, nil, fresh)
		}
		reply(w, KVLinkResponse{Added: len(req.Add), Deleted: res.Deleted, NotFound: res.NotFound, Stated: stated(req), Warnings: warn}, err)
	})
	mux.HandleFunc("POST /kv/search", func(w http.ResponseWriter, r *http.Request) {
		var req KVSearchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ctx, project, hits, err := kvSearch(r.Context(), svc, fromCwd, req)
		reads := req.Uses && !strings.HasPrefix(req.Prefix, store.GlobalPrefix)
		replyUses(ctx, w, svc.Store, project, reads, hits, err)
	})
	mux.HandleFunc("POST /archive", func(w http.ResponseWriter, r *http.Request) {
		var req ArchiveRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := svc.Store.SetArchived(r.Context(), req.ID, req.Archived, req.Why)
		reply(w, res, err)
	})
	mux.HandleFunc("POST /kv/queue", func(w http.ResponseWriter, r *http.Request) {
		// A new endpoint, so an unknown field is refused at once: a misspelt force or order must never run as its default.
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, kvWriteMax))
		dec.DisallowUnknownFields()
		var req kvq.Request
		if err := dec.Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ctx, p := requestProject(r.Context(), fromCwd, svc.Store, req.Project, req.Cwd)
		r, req.Project = r.WithContext(ctx), p
		// the op runs with the project's key, so the event a push sends names it as a reader of the events file compares
		// it; the store resolves the key again, to itself (no other row is touched). A name that does not resolve is left
		// as given, for the op to refuse with the store's own words.
		if key, err := svc.Store.ResolveProject(r.Context(), req.Project); err == nil {
			req.Project = key
		}
		q := kvq.Queue{Store: svc.Store, Notify: in.Notify}
		ans, err := q.Do(r.Context(), req)
		reply(w, ans, err)
	})
	mux.HandleFunc("GET /tail", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
		budget, _ := strconv.Atoi(q.Get("bytes"))
		if budget <= 0 {
			budget = TailDefault
		}
		if !store.ValidOrigin(q.Get("origin")) {
			http.Error(w, "origin: main, subagent or all", http.StatusBadRequest)
			return
		}
		items, next, err := svc.Store.Tail(r.Context(), q.Get("project"), q.Get("origin"), before, min(budget, TailMax))
		if items == nil {
			items = []store.Tailed{} // an empty page is a list, so a reader never has to tell null from nothing
		}
		reply(w, Tail{Items: items, Next: next}, err)
	})
	mux.HandleFunc("POST "+HookPath, func(w http.ResponseWriter, r *http.Request) {
		// no handler: the answer of a server from before /hook, whatever the body, so the client handles the event itself
		if in.Hook == nil {
			http.NotFound(w, r)
			return
		}
		// a new endpoint: an unknown field is refused, so a misspelt one never runs as its default
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, hookMax))
		dec.DisallowUnknownFields()
		var req HookRequest
		if err := dec.Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// an input that is not a JSON object (absent, null, a list, a string) has no event to handle: refused before the
		// hook runs, so the client, seeing a 400, handles it itself and nothing was done twice
		if input := bytes.TrimSpace(req.Input); len(input) == 0 || input[0] != '{' {
			http.Error(w, "input: not a JSON object", http.StatusBadRequest)
			return
		}
		ans, err := in.Hook(r.Context(), req)
		reply(w, ans, err)
	})
	return ownMarked(mux)
}

// requestProject is the project a request names, and the context to serve it with (store.WithRoot: one request, its
// root cache read once). A client from before projects names none: the project of its cwd when it sends one, else the
// global notes. A named project is read by store.ProjectFor: a path or an old name gives its key, so the label a used
// project's row shows reads back as that project. A request with a cwd (the MCP server sends its root) has the cwd's
// project named by fromCwd with the root cache for reading only; the api records the root itself, and only when the
// cwd's project is the project the request names (by an old name or a path, read from the cwd's root) or it names none: a caller in one folder naming
// another project never teaches the cache that folder (store/projectpath_words.md).
// A request that names no project and sends a cwd works in the cwd's project by default: its context is marked with
// that key as the caller's own (store.WithOwn), in place of the header's own (ownMarked): one own project per request.
// A request that names a project and sends a cwd but no own header (the CLI) has the cwd's key as its own too, so a
// caller naming its own new literal is not refused as an unknown word.
func requestProject(ctx context.Context, fromCwd func(string, project.Cache) project.ID, st *store.Store, name, cwd string) (context.Context, string) {
	named := strings.TrimSpace(name) != ""
	if cwd == "" {
		ctx = store.WithRoot(ctx, "")
		if !named {
			return ctx, store.GlobalProject
		}
		return ctx, projectFor(ctx, st, "", name)
	}
	id := fromCwd(cwd, readOnlyRoots{st})
	if named && !sentOwn(ctx) {
		ctx = store.WithOwn(ctx, id.Key)
	}
	own := !named
	if named {
		// the name read as the cwd's project reads it, from the cwd's root: a path relative to the cwd (../P) names the
		// project the request will act in, so a caller naming its own project by such a path is its own
		own = projectFor(store.WithRoot(ctx, id.Root), st, id.Key, name) == id.Key
	}
	root := ""
	if own && id.Root != "" {
		root = id.Root
		if project.IsSha(id.Key) { // the cache holds repositories' root commits only, as project.FromCwd keeps them
			st.PutRootKey(id.Root, id.Key)
		}
	}
	ctx = store.WithRoot(ctx, root)
	if !named { // the cwd's project is the caller's own default: the one an unknown word may be born as
		return store.WithOwn(ctx, id.Key), id.Key
	}
	return ctx, projectFor(ctx, st, id.Key, name)
}

// projectFor is the key store.ProjectFor gives a request's project name as reader reads it; the name as given when the
// store cannot read (the read that follows then says why).
func projectFor(ctx context.Context, st *store.Store, reader, name string) string {
	out, err := st.ProjectFor(ctx, store.ProjectForIn{Reader: reader, Name: name})
	if err != nil {
		return name
	}
	return out.Key
}

// readOnlyRoots is the store's root cache for reading only: requestProject records a root itself, once it knows the
// root is the request's own project's.
type readOnlyRoots struct{ st *store.Store }

func (r readOnlyRoots) RootKey(root string) (string, bool) { return r.st.RootKey(root) }

func (readOnlyRoots) PutRootKey(string, string) {}

// kvSearch is one search of notes as POST /kv/search runs it: the request's project (requestProject), the projects it
// uses when Uses asks, by meaning or by words. It answers the context and the project key the answer is read with; a
// mode it does not know is a kvModeError, refused. With Queries, Query and each of them are searched and the hits joined
// (search.KVSearchMany); without, Query alone, the answer as before.
func kvSearch(ctx context.Context, svc *search.Service, fromCwd func(string, project.Cache) project.ID, req KVSearchRequest) (context.Context, string, []search.KVHit, error) {
	ctx, p := requestProject(ctx, fromCwd, svc.Store, req.Project, req.Cwd)
	if req.Uses {
		ctx = store.WithUses(ctx)
	}
	switch req.Mode {
	case "", KVModeSemantic, KVModeFTS:
	default:
		return ctx, p, nil, kvModeError(req.Mode)
	}
	fts := req.Mode == KVModeFTS
	if len(req.Queries) > 0 {
		hits, err := svc.KVSearchMany(ctx, search.KVSearchManyIn{Project: p, Queries: append([]string{req.Query}, req.Queries...),
			Prefix: req.Prefix, Limit: req.Limit, WithDeleted: req.WithDeleted, FTS: fts})
		return ctx, p, hits, err
	}
	if fts {
		found, err := svc.Store.KVFind(ctx, store.KVFindIn{Project: p, Query: req.Query, Prefix: req.Prefix, Limit: req.Limit, WithDeleted: req.WithDeleted})
		return ctx, p, search.KVFoundHits(found), err
	}
	hits, err := svc.KVSearch(ctx, p, req.Query, req.Prefix, req.Limit, req.WithDeleted)
	return ctx, p, hits, err
}

// KVSearchFor is the hits POST /kv/search answers req with, for a caller in the server's own process: the server's
// hook recall searches here what the socket's /kv/search searches. fromCwd nil: project.FromCwd.
func KVSearchFor(ctx context.Context, svc *search.Service, fromCwd func(string, project.Cache) project.ID, req KVSearchRequest) ([]search.KVHit, error) {
	if fromCwd == nil {
		fromCwd = project.FromCwd
	}
	_, _, hits, err := kvSearch(ctx, svc, fromCwd, req)
	return hits, err
}

// kvModeError is a kv search mode this server does not know: refused (store.ErrRefused, 400), naming the modes it knows.
type kvModeError string

func (m kvModeError) Error() string {
	return fmt.Sprintf("mode %q: %s or %s", string(m), KVModeSemantic, KVModeFTS)
}

func (kvModeError) Is(target error) bool { return target == store.ErrRefused }

// kvWriteMax bounds the body of one /kv/write: a value is at most 500 bytes and a body 8 KiB, so this is thousands of keys.
const kvWriteMax = 4 << 20

// looksLikeGuard says whether an unknown field of /kv/write could be a condition in another spelling (if-absent, IfValue, absent).
func looksLikeGuard(f string) bool {
	n := strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(f))
	return strings.HasPrefix(n, "if") || strings.Contains(n, "absent")
}

// unknownFields names the top-level JSON fields of body that v's struct has no tag for.
func unknownFields(body []byte, v any) []string {
	var raw map[string]json.RawMessage
	if json.Unmarshal(body, &raw) != nil {
		return nil
	}
	known := map[string]bool{}
	t := reflect.TypeOf(v)
	for i := 0; i < t.NumField(); i++ {
		known[strings.ToLower(strings.Split(t.Field(i).Tag.Get("json"), ",")[0])] = true // encoding/json reads names without regard to case
	}
	var out []string
	for f := range raw {
		if !known[strings.ToLower(f)] {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}

// FollowRecommended is the depth a recall walk is told to use.
const FollowRecommended = 5

// CheckFollow refuses a follow that is not a whole depth 0..store.KVWalkMaxDepth, naming the range and the recommended depth;
// the MCP server, whose numbers arrive as floats, asks it before it converts.
func CheckFollow(f float64) error {
	if f < 0 || f > store.KVWalkMaxDepth || f != float64(int(f)) {
		return fmt.Errorf("%w: follow is a depth 0..%d (%d recommended), got %v: 0 no edges, 1 each key's edges, 2 or more also walks the links that far and returns each key met with its head",
			store.ErrRefused, store.KVWalkMaxDepth, FollowRecommended, f)
	}
	return nil
}

// kvRead is a read with its edges: the keys linked to LinkedTo join the named ones, and a Follow of 1 or more hangs each
// key's edges on it. Without both it is the plain read.
func kvRead(ctx context.Context, st *store.Store, req KVReadRequest, at time.Time) ([]store.KV, error) {
	var since time.Time // a span counts back from `at` when the notes are read as they stood then, as age does, else from now
	if req.ChangedSince != "" {
		var err error
		ref := at
		if ref.IsZero() {
			ref = time.Now()
		}
		if since, err = store.ParseWhen(req.ChangedSince, ref, false); err != nil {
			return nil, fmt.Errorf("%w: changed_since: %s", store.ErrRefused, err)
		}
	}
	if err := CheckFollow(float64(req.Follow)); err != nil {
		return nil, err
	}
	switch {
	case req.Context == "" && req.Rerank:
		return nil, fmt.Errorf("%w: rerank orders keys by a context: give context too (limit alone needs none: it caps the plain answer)", store.ErrRefused)
	case req.Context != "" && req.Follow < 2:
		return nil, fmt.Errorf("%w: context ranks the keys a walk reached: give follow 2 or more (%d recommended)", store.ErrRefused, FollowRecommended)
	case req.Limit < 0:
		return nil, fmt.Errorf("%w: limit is 1 or more (with context: default %d ranked keys; without: leave it out to read every key)", store.ErrRefused, search.KVRankLimit)
	case req.LinkedToProject != "" && req.LinkedTo == "":
		return nil, fmt.Errorf("%w: linked_to_project names the project of linked_to: give linked_to too", store.ErrRefused)
	}
	if req.Stale != 0 && req.Stale != 1 {
		return nil, fmt.Errorf("%w: stale is 0 or 1", store.ErrRefused)
	}
	keys := req.Keys
	if req.LinkedTo != "" {
		subj, err := st.KVLinked(ctx, store.KVLinkedIn{Project: req.Project, O: req.LinkedTo, OProject: req.LinkedToProject, At: at})
		if err != nil {
			return nil, err
		}
		if len(subj)+len(keys)+len(req.Prefixes) == 0 {
			return []store.KV{}, nil // nothing is linked to it: an empty list, not a refusal
		}
		keys = append(slices.Clone(keys), subj...)
	}
	// the one read that also reads the projects req.Project uses, when it asks (store.WithUses): the walk, rank and sums
	// act per project, and edges are added below to the project's own and the global rows only
	rctx := ctx
	if req.Uses {
		rctx = store.WithUses(ctx)
	}
	kv, err := st.KVReadFull(rctx, req.Project, keys, req.Prefixes, at, req.WithDeleted, req.Full && !req.KeysOnly)
	if req.Stale == 1 {
		kv = slices.DeleteFunc(kv, func(e store.KV) bool { return !e.Stale })
	}
	if !since.IsZero() {
		kv = slices.DeleteFunc(kv, func(e store.KV) bool { return e.Changed().Before(since) })
	}
	if req.KeysOnly {
		for i := range kv {
			kv[i].Bytes, kv[i].Value = len(kv[i].Value)+kv[i].BodyLen, ""
		}
	}
	if err != nil || req.Follow == 0 {
		return kv, err
	}
	var names []string
	for _, e := range kv {
		if !e.Used {
			names = append(names, e.Key)
		}
	}
	out, in, err := st.KVEdges(ctx, req.Project, names, at)
	if err != nil {
		return nil, err
	}
	for i := range kv {
		if kv[i].Used {
			continue // the edges are the reading project's, by key name: not about a used project's note
		}
		kv[i].Out, kv[i].In = out[kv[i].Key], in[kv[i].Key]
		if req.Inverse || req.Follow >= 2 {
			for j := range kv[i].In {
				kv[i].In[j].Inverse = store.KVInverse[kv[i].In[j].P]
			}
		}
	}
	return kv, nil
}

// KVReadPage is a plain read (follow 0 or 1) that named a limit and no context: Keys are the first Limit keys in key order,
// Total how many the read had before the cut, and Truncated says the cut dropped some.
type KVReadPage struct {
	Keys        []store.KV               `json:"keys"`
	Truncated   bool                     `json:"truncated,omitempty"`
	Total       int                      `json:"total"`
	Sums        map[string]store.KVSumOf `json:"sums,omitempty"`
	Uses        []string                 `json:"uses,omitempty"`         // the projects read beside req.Project (kvuses.go)
	UsesUnknown []string                 `json:"uses_unknown,omitempty"` // the uses names that name no project (kvuses.go)
}

// kvReadPage is kvRead cut at req.Limit; a limit the answer fits in cuts nothing.
func kvReadPage(ctx context.Context, st *store.Store, req KVReadRequest, at time.Time) (KVReadPage, error) {
	kv, err := kvRead(ctx, st, req, at)
	if err != nil {
		return KVReadPage{}, err
	}
	out := KVReadPage{Total: len(kv)}
	out.Keys, out.Truncated = cutAt(kv, req.Limit)
	return out, nil
}

// cutAt keeps the first limit items when there are more and says it cut; a limit of 0 or less, or one the items fit in,
// keeps them all. The plain read's page and a context-less walk cut by it.
func cutAt[T any](xs []T, limit int) ([]T, bool) {
	if limit > 0 && len(xs) > limit {
		return xs[:limit], true
	}
	return xs, false
}

// KVReadWalk answers a read with follow 2 or more: Keys are what follow 1 returns (with inverse names), Reached the keys the
// walk met past them, each once at its shortest depth with its head and the edge that reached it. Truncated says the cap
// (Cap) stopped the walk, or a limit without a context cut Reached: then Total is how many it reached before that cut. With
// a context Reached is ranked, each with a score, RankedBy says what ranked it and RankWhy why a way was passed over (the
// embedder's or reranker's error), so a fallback is never silent.
type KVReadWalk struct {
	Keys        []store.KV               `json:"keys"`
	Reached     []store.Reached          `json:"reached"`
	Truncated   bool                     `json:"truncated,omitempty"`
	Cap         int                      `json:"cap,omitempty"`
	Total       int                      `json:"total,omitempty"`
	RankedBy    string                   `json:"ranked_by,omitempty"`
	RankWhy     []string                 `json:"rank_why,omitempty"`
	Sums        map[string]store.KVSumOf `json:"sums,omitempty"`
	Uses        []string                 `json:"uses,omitempty"`         // the projects read beside req.Project (kvuses.go)
	UsesUnknown []string                 `json:"uses_unknown,omitempty"` // the uses names that name no project (kvuses.go)
}

// kvReadWalk is kvRead whose keys start a walk of req.Follow levels, ranked by req.Context when it names one. Both reads
// see one moment: now, when the request names none, so a write between them cannot show in the walk and not in the keys.
// Without a context no model is asked.
func kvReadWalk(ctx context.Context, svc *search.Service, req KVReadRequest, at time.Time) (KVReadWalk, error) {
	if at.IsZero() {
		at = time.Now()
	}
	kv, err := kvRead(ctx, svc.Store, req, at)
	if err != nil {
		return KVReadWalk{}, err
	}
	var start []string // the project's own and the global rows: a used project's are read, never walked from
	for _, e := range kv {
		if !e.Used {
			start = append(start, e.Key)
		}
	}
	w, err := svc.Store.KVWalk(ctx, store.KVWalkIn{Project: req.Project, Start: start, Depth: req.Follow, At: at, WithDeleted: req.WithDeleted, KeysOnly: req.KeysOnly})
	if err != nil {
		return KVReadWalk{}, err
	}
	// a key a live supersedes link points at is old: marked on the named keys and the reached ones, before any rank; a key
	// reached in another project (Project) is not marked: this scope's supersedes links are not about it
	names := slices.Clone(start)
	for _, r := range w.Reached {
		if r.Project == "" {
			names = append(names, r.Key)
		}
	}
	old, err := svc.Store.KVSupersededBy(ctx, req.Project, names, at)
	if err != nil {
		return KVReadWalk{}, err
	}
	for i := range kv {
		if !kv[i].Used {
			kv[i].SupersededBy = old[kv[i].Key]
		}
	}
	for i := range w.Reached {
		if w.Reached[i].Project == "" {
			w.Reached[i].SupersededBy = old[w.Reached[i].Key]
		}
	}
	out := KVReadWalk{Keys: kv, Reached: w.Reached, Truncated: w.Truncated}
	if w.Truncated {
		out.Cap = store.KVWalkCap
	}
	if req.Context == "" {
		if req.Limit > 0 {
			out.Total = len(out.Reached)
			var cut bool
			out.Reached, cut = cutAt(out.Reached, req.Limit)
			out.Truncated = out.Truncated || cut
		}
		return out, nil
	}
	r, err := svc.KVRank(ctx, search.KVRankIn{Project: req.Project, Reached: w.Reached, Context: req.Context, Rerank: req.Rerank, Limit: req.Limit,
		WithDeleted: req.WithDeleted, Now: at})
	if err != nil {
		return KVReadWalk{}, err
	}
	out.Reached, out.RankedBy, out.RankWhy = r.Reached, r.RankedBy, r.Why
	return out, nil
}

// pageLen is the length a get asked for, bounded by GetDefault: a caller
// reading a byte range from its notes asks for less, never for more.
func pageLen(s string) int {
	if n, err := strconv.Atoi(s); err == nil && n > 0 && n < GetDefault {
		return n
	}
	return GetDefault
}

// Paginate cuts the range offset..offset+n out of the full text, widened to
// rune boundaries: an offset from a note can fall inside a rune.
func Paginate(row store.Row, offset, n int) Page {
	text := row.Text
	row.Text, row.Words, row.Answer = "", "", "" // the text holds both: a range carries only its bytes
	end := min(offset+n, len(text))
	for offset < len(text) && text[offset]&0xC0 == 0x80 {
		offset++
	}
	p := Page{Row: row, TotalBytes: len(text), Offset: offset}
	if offset >= len(text) {
		return p
	}
	for end < len(text) && text[end]&0xC0 == 0x80 {
		end++
	}
	p.Text = text[offset:end]
	if end < len(text) {
		p.NextOffset = end
	}
	return p
}

func reply(w http.ResponseWriter, v any, err error) {
	if errors.Is(err, store.ErrRefused) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// Client asks the socket. It holds no store: `chatlog mcp` and `chatlog search` are only this.
type Client struct {
	http *http.Client
	path string
	// Revive, when set, is called once when nothing answers on the socket (the server exited idle, or never ran);
	// the request is then tried again after the socket answers, within reviveWait.
	Revive func()
	// Own is the caller's own default project (its CHATLOG_PROJECT, or its directory's key), sent on every request as
	// OwnProjectHeader: the one project the store may take as new; "" sends none.
	Own string
}

const reviveWait = 5 * time.Second

// NewClient returns a client of the socket at path.
func NewClient(path string) *Client {
	return &Client{path: path, http: &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
	}}}
}

func (c *Client) do(ctx context.Context, method, path string, body, into any) error {
	_, err := c.doHead(ctx, method, path, body, into)
	return err
}

// doHead is do that also returns the answer's header (nil when no answer came).
func (c *Client) doHead(ctx context.Context, method, path string, body, into any) (http.Header, error) {
	var b []byte
	if body != nil {
		var err error
		if b, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	send := func() (*http.Response, error) {
		var rd io.Reader
		if b != nil {
			rd = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, "http://chatlog"+path, rd)
		if err != nil {
			return nil, err
		}
		c.markOwn(req)
		return c.http.Do(req)
	}
	resp, err := send()
	var op *net.OpError
	if err != nil && c.Revive != nil && errors.As(err, &op) && op.Op == "dial" {
		c.Revive()
		for deadline := time.Now().Add(reviveWait); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if conn, derr := net.DialTimeout("unix", c.path, time.Second); derr == nil {
				conn.Close()
				break
			}
		}
		resp, err = send()
	}
	if err != nil {
		return nil, fmt.Errorf("the chatlog server does not answer, is `chatlog server` running? %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return nil, errors.New(string(bytes.TrimSpace(msg)))
	}
	return resp.Header, json.NewDecoder(resp.Body).Decode(into)
}

// Search runs a search.
func (c *Client) Search(ctx context.Context, r search.Request) (search.Response, error) {
	var out search.Response
	return out, c.do(ctx, http.MethodPost, "/search", r, &out)
}

// Get fetches one page of an exchange: length bytes from offset, or the
// default page when length is 0.
func (c *Client) Get(ctx context.Context, id int64, offset, length int) (Page, error) {
	var out Page
	q := url.Values{"id": {strconv.FormatInt(id, 10)}, "offset": {strconv.Itoa(offset)}, "length": {strconv.Itoa(length)}}
	return out, c.do(ctx, http.MethodGet, "/get?"+q.Encode(), nil, &out)
}

// Status reads the status.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var out Status
	return out, c.do(ctx, http.MethodGet, "/status", nil, &out)
}

// ProjectIn names a project as a caller knows it: an alias, a short or a whole sha. Root, when set, is the repository
// root (or the directory) Name was resolved for without the store: the server answers the key its root cache holds for
// that root, if any (project.Settle). A server from before Root ignores it and resolves Name alone.
type ProjectIn struct{ Name, Root string }

// ProjectOut is the key the store resolved the name to.
type ProjectOut struct {
	Key string `json:"key"`
}

// Project resolves a project name to its key, with the store's one resolver.
func (c *Client) Project(ctx context.Context, in ProjectIn) (ProjectOut, error) {
	var out ProjectOut
	q := url.Values{"name": {in.Name}}
	if in.Root != "" {
		q.Set("root", in.Root)
	}
	return out, c.do(ctx, http.MethodGet, "/project?"+q.Encode(), nil, &out)
}

// ProjectOf is id as the server names it: a caller that resolved its directory without the store (the MCP server, a
// forwarded hook) asks for the key the server's root cache holds for id's root, the key the hooks and the CLI use there
// (project.Settle). An override (Env), an ID with no root, or a server that does not answer leaves id as it is.
func (c *Client) ProjectOf(ctx context.Context, id project.ID) project.ID {
	if id.Env || id.Root == "" {
		return id
	}
	out, err := c.Project(ctx, ProjectIn{Name: id.Key, Root: id.Root})
	if err != nil || out.Key == "" {
		return id
	}
	id.Key = out.Key
	return id
}

// KVRead reads the session's notes. A follow of 2 or more answers another shape: KVReadWalk reads it; so does a limit
// without a context: KVReadPage reads it.
func (c *Client) KVRead(ctx context.Context, r KVReadRequest) ([]store.KV, error) {
	out, err := c.KVReadWithUses(ctx, r)
	return out.Keys, err
}

// KVReadPage reads the session's notes with follow 0 or 1 and a limit: the first Limit keys, the total and whether it cut.
// It refuses a follow of 2 or more (that answer, {keys, reached}, would decode here with reached lost: KVReadWalk reads it)
// and a limit of 0 (the plain array: KVRead reads it). A server older than this refuses a limit without a context, or
// ignores it and answers the plain array: the error says to restart it.
func (c *Client) KVReadPage(ctx context.Context, r KVReadRequest) (KVReadPage, error) {
	if err := readsWith(r, ShapePage); err != nil {
		return KVReadPage{}, err
	}
	var out KVReadPage
	err := c.do(ctx, http.MethodPost, "/kv/read", r, &out)
	if err != nil && (strings.Contains(err.Error(), oldLimitRefusal) || strings.Contains(err.Error(), "cannot unmarshal array")) {
		err = fmt.Errorf("%w (%s)", err, oldLimitRestart)
	}
	return out, err
}

// oldLimitRefusal is how a server from before a limit without a context refused it; oldLimitRestart says what to do.
const (
	oldLimitRefusal = "rerank and limit rank a walk by a context"
	oldLimitRestart = "the chatlog server is older than this client and refuses or ignores a limit without a context: restart it with the new binary"
)

// KVReadWalk reads the session's notes with follow 2 or more: the keys and what the walk reached past them. A server
// older than the walk refuses it as "follow is 0 or 1", one older than the rank ignores a context and answers no
// ranked_by, and one older than a limit without a context refuses it or answers more reached keys than the limit: in each
// case the error says to restart the server with this binary.
func (c *Client) KVReadWalk(ctx context.Context, r KVReadRequest) (KVReadWalk, error) {
	var out KVReadWalk
	err := c.do(ctx, http.MethodPost, "/kv/read", r, &out)
	switch {
	case err != nil && strings.Contains(err.Error(), "follow is 0 or 1"):
		err = fmt.Errorf("%w (the chatlog server is older than this client and takes no depth: restart it with the new binary)", err)
	case err != nil && strings.Contains(err.Error(), oldLimitRefusal):
		err = fmt.Errorf("%w (%s)", err, oldLimitRestart)
	case err == nil && r.Context != "" && out.RankedBy == "":
		err = errors.New("the chatlog server is older than this client and ranks nothing by a context: restart it with the new binary")
	case err == nil && r.Context == "" && r.Limit > 0 && len(out.Reached) > r.Limit:
		err = errors.New(oldLimitRestart)
	}
	return out, err
}

// KVWrite writes the session's notes.
func (c *Client) KVWrite(ctx context.Context, r KVWriteRequest) (KVWriteResponse, error) {
	var out KVWriteResponse
	return out, c.do(ctx, http.MethodPost, "/kv/write", r, &out)
}

// KVLink adds and deletes links between the session's notes. A server older than by writes the edges and drops their
// by without a word: that is an error here, after the write, so the caller knows to restart the server and link again.
func (c *Client) KVLink(ctx context.Context, r KVLinkRequest) (KVLinkResponse, error) {
	var out KVLinkResponse
	if err := c.do(ctx, http.MethodPost, "/kv/link", r, &out); err != nil {
		return out, err
	}
	if n := stated(r); out.Stated != n {
		return out, fmt.Errorf("the server wrote the edges but dropped by on %d of them: it is older than this client; restart `chatlog server` and link them again", n-out.Stated)
	}
	return out, nil
}

// stated counts the added links of a request that say who stated them (a delete's by is not kept: it ends the edge).
func stated(r KVLinkRequest) int {
	n := 0
	for _, l := range r.Add {
		if l.By != "" {
			n++
		}
	}
	return n
}

// KVSearch finds the session's notes by meaning.
func (c *Client) KVSearch(ctx context.Context, r KVSearchRequest) ([]search.KVHit, error) {
	out, err := c.KVSearchWithUses(ctx, r)
	return out.Hits, err
}

// Info asks what the server can do; a server from before /info fails it (404).
func (c *Client) Info(ctx context.Context) (Info, error) {
	var out Info
	return out, c.do(ctx, http.MethodGet, "/info", nil, &out)
}

// Archive archives a row, or restores it and lists the archived rows next to it.
func (c *Client) Archive(ctx context.Context, r ArchiveRequest) (store.Restored, error) {
	var out store.Restored
	return out, c.do(ctx, http.MethodPost, "/archive", r, &out)
}

// KVQueue runs one op of a kv prefix used as a queue, task list and pub/sub log (docs/kv-queue.md).
func (c *Client) KVQueue(ctx context.Context, r kvq.Request) (kvq.Answer, error) {
	var out kvq.Answer
	err := c.do(ctx, http.MethodPost, "/kv/queue", r, &out)
	if err != nil && strings.HasPrefix(err.Error(), "404 page not found") {
		// a server from before kv_queue: say what to do instead of the bare 404
		return out, fmt.Errorf("the chatlog server has no kv_queue (an older binary): restart `chatlog server` with this one (%w)", err)
	}
	return out, err
}

// Tail fetches one page of a project's latest exchanges of one origin ("" is the user's own session).
func (c *Client) Tail(ctx context.Context, project, origin string, before int64, bytes int) (Tail, error) {
	var out Tail
	q := url.Values{"project": {project}, "origin": {origin}, "before": {strconv.FormatInt(before, 10)}, "bytes": {strconv.Itoa(bytes)}}
	return out, c.do(ctx, http.MethodGet, "/tail?"+q.Encode(), nil, &out)
}
