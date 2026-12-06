// Package migrations embeds the SQL schema migrations into the binary.
package migrations

import "embed"

// FS holds the goose migrations (*.sql).
//
//go:embed *.sql
var FS embed.FS
