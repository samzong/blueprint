package blueprint

import "embed"

//go:embed all:skill/blueprint
var EmbeddedSkillFS embed.FS

//go:embed all:assets
var EmbeddedAssetsFS embed.FS
