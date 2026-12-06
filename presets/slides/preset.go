package slides

import (
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/presets/slides/shell"
)

type PresetSlides struct{}

var _ catalog.Preset = (*PresetSlides)(nil)

func New() *PresetSlides { return &PresetSlides{} }
func init()              { catalog.Register(New()) }
func (*PresetSlides) Spec() catalog.PresetSpec {
	return shell.Spec(catalog.PresetSlides, "slides.html")
}
func (*PresetSlides) Create(ctx catalog.BuildContext) (string, error) {
	return shell.Build(ctx, "slides", "slides.html", document)
}
func (*PresetSlides) Check(ctx catalog.CheckContext) error { return shell.Check(ctx, "slides") }
func (*PresetSlides) StageSite(ctx catalog.BuildContext, dst string) (catalog.SiteOutput, error) {
	return shell.Stage(ctx, dst, "slides", "slides.html", document)
}
