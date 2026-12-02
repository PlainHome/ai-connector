package catalog

import "embed"

//go:embed steps.json assistants.json ideas.json languages.json promise.json installways.json locales rules rules_legacy
var files embed.FS
