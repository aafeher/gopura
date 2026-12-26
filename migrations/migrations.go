// Package migrations holds the changes of the database schema.
package migrations

import "embed"

// FS contains the SQL files. They run in the order of their numbers.
//
//go:embed *.sql
var FS embed.FS
