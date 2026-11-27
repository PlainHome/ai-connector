package catalog

import "embed"

//go:embed steps.json assistants.json ideas.json languages.json promise.json locales rules rules_legacy
var files embed.FS
