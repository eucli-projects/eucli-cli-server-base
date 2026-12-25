package euclicliserverbase

import "embed"

// EmbeddedDocs embeds offline guide documents directly into the thin CLI binary.
//
//go:embed docs/overview.md docs/usage.md
var EmbeddedDocs embed.FS

// EmbeddedVersion embeds version.json so both binaries report one single source of truth version.
//
//go:embed version.json
var EmbeddedVersion []byte
