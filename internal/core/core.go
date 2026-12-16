// Package core registers the manifest of the core (its permissions).
package core

import (
	_ "embed"

	"github.com/mtsonline/tickytally/internal/plugin"
)

//go:embed plugin.json
var manifest []byte

func init() { plugin.Register(manifest, nil, nil) }
