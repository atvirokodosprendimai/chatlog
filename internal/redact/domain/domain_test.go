// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"strings"
	"testing"
)

// Every value below is invented. Each row names a shape the transcripts can hold. A row either keeps the text whole
// (same: ordinary talk about tokens must survive, or search for those words would find nothing) or removes secret,
// leaves a marker and keeps keep.
func TestRedact(t *testing.T) {
	type want struct {
		same   bool
		secret string
		keep   string
	}
	tests := []struct {
		name string
		in   RedactIn
		want want
	}{
		{"anthropic oauth", RedactIn{"use sk-ant-oat01-INVENTEDinvented_123-abc now"}, want{secret: "INVENTEDinvented", keep: "use "}},
		{"generic sk key", RedactIn{"OPENAI sk-abcdefghijklmnopqrstuvwx1234 here"}, want{secret: "abcdefghijklmnop", keep: "OPENAI"}},
		{"github token", RedactIn{"ghp_abcdefghijklmnopqrstuvwxyz0123456789"}, want{secret: "abcdefghijklmnop"}},
		{"aws key id", RedactIn{"id AKIAABCDEFGHIJKLMNOP end"}, want{secret: "ABCDEFGHIJKLMNOP", keep: " end"}},
		{"key=value", RedactIn{"API_KEY=hunter2abc next"}, want{secret: "hunter2abc", keep: "API_KEY="}},
		{"token: value", RedactIn{`token: "abc.def-ghi" rest`}, want{secret: "abc.def-ghi", keep: "token"}},
		{"password=value", RedactIn{"mysql --password=s3cr3t!x db"}, want{secret: "s3cr3t!x", keep: " db"}},
		{"env oauth", RedactIn{"CLAUDE_CODE_OAUTH_TOKEN=whatever123"}, want{secret: "whatever123", keep: "CLAUDE_CODE_OAUTH_TOKEN="}},
		{"json escaped", RedactIn{`{\"client_secret\":\"zzzsecretzzz\"}`}, want{secret: "zzzsecretzzz", keep: "client_secret"}},
		{"bearer", RedactIn{"Authorization: Bearer abc123.def456-ghi"}, want{secret: "abc123.def456", keep: "Authorization"}},
		{"basic auth header", RedactIn{"Authorization: Basic dXNlcjpwYXNz"}, want{secret: "dXNlcjpwYXNz", keep: "Authorization"}},
		{"jwt", RedactIn{"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.abcDEF123_-x"}, want{secret: "eyJzdWIiOiIxMjM0In0"}},
		{"private key", RedactIn{"a\n-----BEGIN OPENSSH PRIVATE KEY-----\nAAAAinvented\nBBBB\n-----END OPENSSH PRIVATE KEY-----\nb"}, want{secret: "AAAAinvented", keep: "\nb"}},
		{"private key unterminated", RedactIn{"-----BEGIN RSA PRIVATE KEY-----\nCCCCinvented\n"}, want{secret: "CCCCinvented"}},
		{"dsn", RedactIn{"postgres://app:pa55word@db.example:5432/x"}, want{secret: "pa55word", keep: "postgres://app:"}},
		{"dsn keeps host", RedactIn{"mysql://root:toor1@h1/db"}, want{secret: "toor1", keep: "@h1/db"}},
		{"url query", RedactIn{"https://x.example/a?access_token=qqq111&b=2"}, want{secret: "qqq111", keep: "&b=2"}},
		{"api key header", RedactIn{"curl -H 'X-Api-Key: k3y-invented-77' x"}, want{secret: "k3y-invented-77", keep: "X-Api-Key: "}},
		{"cookie header", RedactIn{"Cookie: sid=abcinvented42"}, want{secret: "abcinvented42", keep: "Cookie: "}},
		{"bare authorization", RedactIn{"Authorization: abcdefINVENTED0123456789"}, want{secret: "abcdefINVENTED", keep: "Authorization: "}},
		{"db pass", RedactIn{"DB_PASS=hunter2x psql"}, want{secret: "hunter2x", keep: "DB_PASS="}},
		{"passphrase", RedactIn{"passphrase: correcthorse"}, want{secret: "correcthorse", keep: "passphrase"}},
		{"auth key", RedactIn{`{"auth":"abcAUTHinvented"}`}, want{secret: "abcAUTHinvented", keep: "auth"}},
		{"session key", RedactIn{"session=sessINVENTED99"}, want{secret: "sessINVENTED99", keep: "session="}},
		{"cookie whole header", RedactIn{"Cookie: a=1; session=abcdefINVENTED"}, want{secret: "abcdefINVENTED", keep: "Cookie: "}},
		{"prose tokens", RedactIn{"bge m3 tai 4000 tokens should fit"}, want{same: true}},
		{"prose password prompt", RedactIn{"the password prompt appeared"}, want{same: true}},
		{"prose url port", RedactIn{"https://example.com/path:8080"}, want{same: true}},
		{"prose token budget", RedactIn{"token budget is small"}, want{same: true}},
		{"prose author", RedactIn{"Author: Jane Doe <jane@example.com>"}, want{same: true}},
		{"prose session ended", RedactIn{"the session ended at noon"}, want{same: true}},
		{"prose compass", RedactIn{"compass: north"}, want{same: true}},
		{"prose bypass", RedactIn{"bypass=on"}, want{same: true}},
		{"prose oauth", RedactIn{"oauth=enabled"}, want{same: true}},
		{"empty", RedactIn{""}, want{same: true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Redact(tc.in).Text
			if tc.want.same {
				if got != tc.in.Text {
					t.Fatalf("changed %q to %q", tc.in.Text, got)
				}
				return
			}
			if strings.Contains(got, tc.want.secret) {
				t.Fatalf("secret left in %q", got)
			}
			if !strings.Contains(got, Marker) {
				t.Fatalf("no marker in %q", got)
			}
			if tc.want.keep != "" && !strings.Contains(got, tc.want.keep) {
				t.Fatalf("lost %q in %q", tc.want.keep, got)
			}
		})
	}
}

func TestDotenv(t *testing.T) {
	tests := []struct {
		name string
		in   DotenvIn
		want DotenvOut
	}{
		{"bare name", DotenvIn{"cat .env"}, DotenvOut{[]string{".env"}}},
		{"suffix name", DotenvIn{"cat .env.local x"}, DotenvOut{[]string{".env.local"}}},
		{"prefix name", DotenvIn{"cp prod.env /tmp"}, DotenvOut{[]string{"prod.env"}}},
		{"glob", DotenvIn{"cat .env*"}, DotenvOut{[]string{".env"}}},
		{"two names", DotenvIn{"ls .env/ ; cat a.env"}, DotenvOut{[]string{".env", "a.env"}}},
		{"none", DotenvIn{"no secrets here"}, DotenvOut{}},
		{"empty", DotenvIn{""}, DotenvOut{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Dotenv(tc.in)
			if !slices.Equal(got.Names, tc.want.Names) {
				t.Fatalf("names %q, want %q", got.Names, tc.want.Names)
			}
		})
	}
}

func TestDotenvCall(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want string
	}{
		{"one", []string{".env"}, "[touches .env: content not recorded]"},
		{"two", []string{".env", "a.env"}, "[touches .env a.env: content not recorded]"},
		{"none", nil, "[touches : content not recorded]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DotenvCall(tc.in); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
