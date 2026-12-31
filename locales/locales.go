// Package locales contains the texts that the program itself needs. The interface has its own copy of the others.
package locales

import "embed"

// Mails has a file mail.json in a folder for each language.
//
//go:embed */mail.json
var Mails embed.FS

// Health has the texts of the command doctor, which speaks English like the others.
//
//go:embed en/health.json
var Health []byte
