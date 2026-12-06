package prototype

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/bundler"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	htmlpreset "github.com/samzong/blueprint/presets/html"
	"github.com/samzong/blueprint/presets/slides/shell"
)

type Lite struct{}

func (Lite) Spec() catalog.PresetSpec {
	return catalog.PresetSpec{ID: catalog.PresetPrototypeLite, Delivery: catalog.KindStaticSingle, SupportsUserTheme: true, SupportsOutputFlag: true, CompiledSources: []string{"src/App.tsx"}, Summary: "React bundled into one offline HTML file"}
}

func (p Lite) Create(ctx catalog.BuildContext) (string, error) {
	if err := htmlpreset.RunContext(ctx.Context).Err(); err != nil {
		return "", err
	}
	if err := htmlpreset.Scaffold(ctx.ProjectRoot, "prototype-lite"); err != nil {
		return "", err
	}
	source, err := htmlpreset.Read(ctx.ProjectRoot, "src/App.tsx")
	if os.IsNotExist(err) {
		entry, err := filepath.Abs(filepath.Join(ctx.ProjectRoot, "index.html"))
		if err != nil {
			return "", err
		}
		return entry, p.Check(catalog.CheckContext{Context: ctx.Context, ProjectRoot: ctx.ProjectRoot, EntryPath: entry})
	}
	if err != nil {
		return "", err
	}
	_, themeCSS, _, err := shell.Theme(ctx, shell.Config{}, "prototype-lite")
	if err != nil {
		return "", err
	}
	css, err := htmlpreset.Read(ctx.ProjectRoot, "src/style.css")
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	hash, err := sourceHash(ctx.ProjectRoot, ctx.OutputPath)
	if err != nil {
		return "", err
	}
	absProject, err := filepath.Abs(ctx.ProjectRoot)
	if err != nil {
		return "", err
	}
	data, err := bundler.BundleInlineHTML(htmlpreset.RunContext(ctx.Context), bundler.InlineBundleOptions{ProjectRoot: ctx.ProjectRoot, EntryPath: "src/App.tsx", SourceCode: source, Title: filepath.Base(absProject), ThemeCSS: themeCSS, ExtraCSS: string(css), Minify: true})
	if err != nil {
		return "", err
	}
	if err := htmlpreset.CheckContent("prototype-lite", data, false); err != nil {
		return "", err
	}
	return htmlpreset.WriteOutput(ctx.ProjectRoot, ctx.OutputPath, htmlkit.InjectBuildStamp(data, "prototype-lite", hash))
}

func (Lite) Check(ctx catalog.CheckContext) error {
	if err := htmlpreset.RunContext(ctx.Context).Err(); err != nil {
		return err
	}
	entry := ctx.EntryPath
	if entry == "" {
		entry = "index.html"
	}
	data := ctx.HTML
	if len(data) == 0 {
		var err error
		data, err = htmlpreset.ReadEntry(ctx.ProjectRoot, entry)
		if err != nil {
			return err
		}
	}
	_, err := htmlpreset.Read(ctx.ProjectRoot, "src/App.tsx")
	if os.IsNotExist(err) {
		return htmlpreset.CheckContent(entry, data, false)
	}
	if err != nil {
		return err
	}
	hash, err := sourceHash(ctx.ProjectRoot, entry)
	if err != nil {
		return err
	}
	if !htmlkit.VerifyFastCheck(data, "prototype-lite", hash) {
		return fmt.Errorf("prototype-lite: sources changed or output was modified; rebuild the Artifact")
	}
	return nil
}

func (p Lite) StageSite(ctx catalog.BuildContext, dst string) (catalog.SiteOutput, error) {
	target, resolvedDst, err := htmlpreset.PrepareStageDirectory(ctx.ProjectRoot, dst)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	target.Close()
	ctx.OutputPath = filepath.Join(resolvedDst, "index.html")
	_, err = htmlpreset.Read(ctx.ProjectRoot, "src/App.tsx")
	var entry string
	if os.IsNotExist(err) {
		err = p.Check(catalog.CheckContext{Context: ctx.Context, ProjectRoot: ctx.ProjectRoot})
		if err == nil {
			data, readErr := htmlpreset.Read(ctx.ProjectRoot, "index.html")
			err = readErr
			if err == nil {
				entry, err = htmlpreset.WriteOutput(ctx.ProjectRoot, ctx.OutputPath, data)
			}
		}
	} else if err == nil {
		entry, err = p.Create(ctx)
	}
	return catalog.SiteOutput{RootDir: resolvedDst, EntryFile: entry, SingleFile: true}, err
}
