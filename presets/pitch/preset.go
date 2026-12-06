package pitch

import (
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/presets/slides/shell"
)

type PresetPitch struct{}

var _ catalog.Preset = (*PresetPitch)(nil)

func New() *PresetPitch { return &PresetPitch{} }
func init()             { catalog.Register(New()) }
func (*PresetPitch) Spec() catalog.PresetSpec {
	return shell.Spec(catalog.PresetPitch, "sections.html")
}
func (*PresetPitch) Create(ctx catalog.BuildContext) (string, error) {
	return shell.Build(ctx, "pitch", "sections.html", document)
}
func (*PresetPitch) Check(ctx catalog.CheckContext) error { return shell.Check(ctx, "pitch") }
func (*PresetPitch) StageSite(ctx catalog.BuildContext, dst string) (catalog.SiteOutput, error) {
	return shell.Stage(ctx, dst, "pitch", "sections.html", document)
}
