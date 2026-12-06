package prototype

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/bundler"
	"github.com/samzong/blueprint/internal/catalog"
	htmlpreset "github.com/samzong/blueprint/presets/html"
	"github.com/samzong/blueprint/presets/slides/shell"
)

type App struct{ ID catalog.PresetID }

func init() {
	catalog.Register(Lite{})
	catalog.Register(App{ID: catalog.PresetPrototypeFull})
}

func (p App) Spec() catalog.PresetSpec {
	return catalog.PresetSpec{ID: p.ID, Delivery: catalog.KindBundledApp, SupportsUserTheme: true, CompiledSources: []string{"src/main.tsx", "src/App.tsx"}, Summary: "React app compiled without Node"}
}

func (p App) Create(ctx catalog.BuildContext) (string, error) {
	if err := htmlpreset.RunContext(ctx.Context).Err(); err != nil {
		return "", err
	}
	if err := htmlpreset.Scaffold(ctx.ProjectRoot, string(p.ID)); err != nil {
		return "", err
	}
	entry, err := filepath.Abs(filepath.Join(ctx.ProjectRoot, "index.html"))
	if err != nil {
		return "", err
	}
	temporary, err := os.MkdirTemp("", "blueprint-app-create-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temporary)
	if _, err := p.StageSite(ctx, temporary); err != nil {
		return "", err
	}
	return entry, nil
}

func (p App) Check(ctx catalog.CheckContext) error {
	temporary, err := os.MkdirTemp("", "blueprint-app-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temporary)
	_, err = p.StageSite(catalog.BuildContext{Context: ctx.Context, ProjectRoot: ctx.ProjectRoot}, temporary)
	return err
}

func (p App) StageSite(ctx catalog.BuildContext, dst string) (catalog.SiteOutput, error) {
	if err := validateSources(ctx.ProjectRoot); err != nil {
		return catalog.SiteOutput{}, err
	}
	_, themeCSS, _, err := shell.Theme(ctx, shell.Config{}, string(p.ID))
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	target, resolvedDst, err := htmlpreset.PrepareStageDirectory(ctx.ProjectRoot, dst)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	target.Close()
	result, err := bundler.BundleAppDir(htmlpreset.RunContext(ctx.Context), bundler.AppBundleOptions{ProjectRoot: ctx.ProjectRoot, EntryPath: "src/main.tsx", OutDir: resolvedDst, ThemeCSS: themeCSS, Minify: true})
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	data, err := os.ReadFile(result.EntryHTML)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	if err := htmlpreset.CheckContent(result.EntryHTML, data, true); err != nil {
		return catalog.SiteOutput{}, fmt.Errorf("%s: %w", p.ID, err)
	}
	return catalog.SiteOutput{RootDir: resolvedDst, EntryFile: result.EntryHTML}, nil
}
