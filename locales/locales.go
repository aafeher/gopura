// Package locales contains the texts that the program itself needs. The interface has its own copy of the others.
package locales

import "embed"

// Mails has a file mail.json in a folder for each language.
//
//go:embed */mail.json
var Mails embed.FS
