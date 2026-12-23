// Package migrations embeds Goose SQL migrations of the KASPIGOODS schema.
package migrations

import "embed"

// FS contains all *.sql migrations in version order.
//
//go:embed *.sql
var FS embed.FS
