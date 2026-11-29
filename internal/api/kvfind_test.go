// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
)

// mode fts answers from the full-text index: this server has no embedder, so a search by meaning could not answer at all.
func TestKVSearchModeFTSFindsByWordsWithoutAnEmbedder(t *testing.T) {
	srv, st := server(t)
	if _, err := st.KVWrite(context.Background(), "p", map[string]string{"fact/gate": "deploys pass the quokka gate", "fact/other": "nothing"}, nil); err != nil {
		t.Fatal(err)
	}
	code, body := post(t, srv, "/kv/search", `{"project":"p","query":"quokka","mode":"fts"}`)
	var hits []search.KVHit
	if code != 200 || json.Unmarshal([]byte(body), &hits) != nil || len(hits) != 1 || hits[0].Key != "fact/gate" || hits[0].Score <= 0 {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := post(t, srv, "/kv/search", `{"project":"p","query":"quokka","mode":"psychic"}`); code != 400 || !strings.Contains(body, "fts") {
		t.Fatalf("an unknown mode: %d %s", code, body)
	}
}

func TestInfoNamesTheKVModesAndTheHermesFilesRead(t *testing.T) {
	srv := httptest.NewServer(Serve(ServeIn{Svc: &search.Service{}, Hermes: func() []string { return []string{"/h/.hermes/state.db"} }}))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/info")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var info Info
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil || len(info.KVSearchModes) != 2 || info.KVSearchModes[1] != KVModeFTS ||
		len(info.Hermes) != 1 || info.Hermes[0] != "/h/.hermes/state.db" {
		t.Fatalf("%+v %v", info, err)
	}
}
