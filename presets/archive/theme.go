package archive

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
)

func resolveBuildTheme(projectRoot string, ctx catalog.BuildContext, cfg archiveConfig) (*themes.ThemePlan, string, string, string, error) {
	if ctx.NoTheme {
		if ctx.ThemeID != "" {
			return nil, "", "", "", fmt.Errorf("theme and no-theme cannot be used together")
		}
		return &themes.ThemePlan{RemoveSnapshot: true}, "", "", "", nil
	}
	manifest, err := workspace.ReadManifest(projectRoot)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, "", "", "", err
	}
	if manifest != nil && manifest.Kind != catalog.KindDocs {
		return nil, "", "", "", fmt.Errorf("%s: kind is %s, not docs", workspace.ManifestFilename, manifest.Kind)
	}
	if ctx.ThemeID != "" && cfg.Theme != "" && ctx.ThemeID != cfg.Theme {
		return nil, "", "", "", fmt.Errorf("--theme %q conflicts with docs config theme %q", ctx.ThemeID, cfg.Theme)
	}
	if manifest != nil && manifest.Theme != nil && (ctx.ThemeID == "" || ctx.ThemeID == manifest.Theme.ID) {
		if cfg.Theme != "" && cfg.Theme != manifest.Theme.ID {
			return nil, "", "", "", fmt.Errorf("docs config theme %q conflicts with recorded Theme snapshot %q; pass --theme or --no-theme", cfg.Theme, manifest.Theme.ID)
		}
		if err := themes.VerifySnapshot(projectRoot, manifest.Theme); err != nil {
			return nil, "", "", "", err
		}
		snapshot := filepath.Join(projectRoot, ".blueprint", "theme")
		result := themes.EvaluateThemeDirectory(snapshot, manifest.Theme.ID)
		if result.Validated == nil {
			return nil, "", "", "", fmt.Errorf("theme: %v", result.Check.Failures)
		}
		css, js, err := compileDocsTheme(result.Validated)
		if err != nil {
			return nil, "", "", "", err
		}
		plan := &themes.ThemePlan{
			AnnouncedThemeID: manifest.Theme.ID,
			ExistingProject:  true,
			PreservedTheme:   manifest.Theme,
			ThemeRecord:      manifest.Theme,
		}
		return plan, manifest.Theme.ID, css, js, nil
	}
	plan, err := themes.ResolveThemePlanIn(themes.ProjectScopeForTarget(ctx.WorkingDir, projectRoot), projectRoot, catalog.KindDocs, ctx.ThemeID, ctx.NoTheme)
	if err != nil {
		return nil, "", "", "", err
	}
	if plan.ValidatedTheme != nil {
		if cfg.Theme != "" && plan.ValidatedTheme.ID != cfg.Theme {
			return nil, "", "", "", fmt.Errorf("--theme %q conflicts with docs config theme %q", plan.ValidatedTheme.ID, cfg.Theme)
		}
		css, js, err := compileDocsTheme(plan.ValidatedTheme)
		if err != nil {
			return nil, "", "", "", err
		}
		return plan, plan.ValidatedTheme.ID, css, js, nil
	}
	if plan.AnnouncedThemeID != "" && plan.TokenCSS != "" {
		return plan, plan.AnnouncedThemeID, plan.TokenCSS, "", nil
	}
	if err := themes.VerifySnapshot(projectRoot, nil); err != nil {
		return nil, "", "", "", err
	}
	if cfg.Theme != "" {
		trusted, err := themes.LoadScopedTheme(themes.ProjectScopeForTarget(ctx.WorkingDir, projectRoot), cfg.Theme)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				if css, ok := themes.LegacyTokenCSS(cfg.Theme); ok {
					return plan, cfg.Theme, css, "", nil
				}
				return nil, "", "", "", fmt.Errorf("docs config references unknown user theme %q; check \"blueprint theme list\" or remove \"theme\"", cfg.Theme)
			}
			return nil, "", "", "", err
		}
		css, js, err := compileDocsTheme(trusted)
		if err != nil {
			return nil, "", "", "", err
		}
		return plan, trusted.ID, css, js, nil
	}
	return plan, "", "", "", nil
}

func compileDocsTheme(theme *themes.ValidatedTheme) (string, string, error) {
	if theme.Metadata.Kind != "" && theme.Metadata.Kind != catalog.KindDocs {
		return "", "", fmt.Errorf("theme %q targets %s, not docs", theme.ID, theme.Metadata.Kind)
	}
	return themes.CompileAssets(theme)
}

func collectThemeSnapshotFiles(projectRoot string) ([]string, error) {
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if _, err := root.Lstat(".blueprint/theme"); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var files []string
	err = fs.WalkDir(root.FS(), ".blueprint/theme", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s: source symlinks are not supported", name)
		}
		if !d.IsDir() {
			files = append(files, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}
