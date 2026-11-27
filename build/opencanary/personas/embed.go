// Package personas embeds the lure persona files (ADR-0019) so the
// birdcage binary can render them: `birdcage persona render`.
package personas

import "embed"

// FS holds base.json and one JSON file per persona.
//
//go:embed *.json
var FS embed.FS
