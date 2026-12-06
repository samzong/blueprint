package briefing

import (
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/presets/slides/shell"
)

type PresetBriefing struct{}

var _ catalog.Preset = (*PresetBriefing)(nil)

func New() *PresetBriefing { return &PresetBriefing{} }
func init()                { catalog.Register(New()) }
func (*PresetBriefing) Spec() catalog.PresetSpec {
	return shell.Spec(catalog.PresetBriefing, "slides.html")
}
func (*PresetBriefing) Create(ctx catalog.BuildContext) (string, error) {
	return shell.Build(ctx, "briefing", "slides.html", document)
}
func (*PresetBriefing) Check(ctx catalog.CheckContext) error { return shell.Check(ctx, "briefing") }
func (*PresetBriefing) StageSite(ctx catalog.BuildContext, dst string) (catalog.SiteOutput, error) {
	return shell.Stage(ctx, dst, "briefing", "slides.html", document)
}
