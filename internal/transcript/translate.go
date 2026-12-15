// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package transcript

import (
	"path/filepath"

	"github.com/atvirokodosprendimai/chatlog/internal/redact"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript/domain"
)

// The redaction and the file's path are not pure, so the domain never sees them: these funcs map them into its values.

// redaction hands the secret redaction to the domain as plain funcs.
func redaction() domain.Redaction {
	return domain.Redaction{
		String:       redact.String,
		DotenvNames:  redact.DotenvNames,
		DotenvCall:   redact.DotenvCall,
		DotenvOutput: redact.DotenvOutput,
	}
}

// configOf maps one read to what the domain knows of it: the path as the exchanges name it, its base name, whether it
// is a subagent's file (its directory is named subagents), the machine prefixes and the redaction.
func configOf(in ReadIn) domain.Config {
	return domain.Config{
		Source:  in.Path,
		Base:    filepath.Base(in.Path),
		IsSub:   filepath.Base(filepath.Dir(in.Path)) == "subagents",
		Machine: in.Machine,
		Redact:  redaction(),
	}
}
