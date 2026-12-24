package locales

import "embed"

// Messages contains the shared browser and server message catalogs.
//
//go:embed messages/*.json
var Messages embed.FS

// Registry describes the languages available to the browser and server.
//
//go:embed languages.json
var Registry []byte
