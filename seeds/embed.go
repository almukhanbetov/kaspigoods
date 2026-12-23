// Package seeds embeds SQL seed sets.
//
//	reference/ — real public reference data (ISO 3166 countries, units of measurement)
//	demo/      — fictional demo catalog, data source "demo" (is_demo = true). NOT Kaspi data.
package seeds

import "embed"

// FS contains seed sets as directories of *.sql files executed in name order.
//
//go:embed reference/*.sql demo/*.sql
var FS embed.FS
