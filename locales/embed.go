package locales

import "embed"

// FS embeds all shipped translation catalogs (locales/<lang>/*.json).
//
//go:embed en/*.json pt-BR/*.json
var FS embed.FS
