// Package ui embeds the built Svelte application.
package ui

import "embed"

// Dist holds the output of `bun run build` (index.html plus hashed assets,
// fonts and images).
//
//go:embed dist
var Dist embed.FS
