package slides

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
)

func resolveTheme(ctx catalog.BuildContext, cfg Config) (string, string, string, string, error) {
	if ctx.NoTheme {
		return "", "", "", "", nil
	}
	manifest, err := workspace.ReadManifest(ctx.ProjectRoot)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", "", "", err
	}
	if manifest != nil && manifest.Kind != catalog.KindSlides {
		return "", "", "", "", fmt.Errorf("%s: kind is %s, not slides", workspace.ManifestFilename, manifest.Kind)
	}
	if ctx.ThemeID != "" && cfg.Theme != "" && ctx.ThemeID != cfg.Theme {
		return "", "", "", "", fmt.Errorf("--theme %q conflicts with src/slides.json theme %q", ctx.ThemeID, cfg.Theme)
	}
	snapshot := filepath.Join(ctx.ProjectRoot, ".blueprint", "theme")
	if manifest != nil && manifest.Theme != nil && (ctx.ThemeID == "" || ctx.ThemeID == manifest.Theme.ID) {
		if cfg.Theme != "" && cfg.Theme != manifest.Theme.ID {
			return "", "", "", "", fmt.Errorf("src/slides.json theme %q conflicts with recorded Theme snapshot %q; pass --theme or --no-theme", cfg.Theme, manifest.Theme.ID)
		}
		if err := themes.VerifySnapshot(ctx.ProjectRoot, manifest.Theme); err != nil {
			return "", "", "", "", err
		}
		result := themes.EvaluateThemeDirectory(snapshot, manifest.Theme.ID)
		if result.Validated == nil {
			return "", "", "", "", fmt.Errorf("theme: %v", result.Check.Failures)
		}
		return compileSlidesTheme(result.Validated)
	}
	if ctx.ThemeID != "" {
		if _, err := os.Lstat(snapshot); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				if _, loadErr := themes.LoadScopedTheme(themes.ProjectScopeForTarget(ctx.WorkingDir, ctx.ProjectRoot), ctx.ThemeID); errors.Is(loadErr, fs.ErrNotExist) {
					if css, ok := themes.LegacyTokenCSS(ctx.ThemeID); ok {
						return ctx.ThemeID, css, "", "", nil
					}
				} else if loadErr != nil {
					return "", "", "", "", loadErr
				}
			}
			return "", "", "", "", fmt.Errorf("theme %q requires a verified project snapshot", ctx.ThemeID)
		}
		result := themes.EvaluateThemeDirectory(snapshot, ctx.ThemeID)
		if result.Validated == nil {
			return "", "", "", "", fmt.Errorf("theme %q requires a verified project snapshot", ctx.ThemeID)
		}
		return compileSlidesTheme(result.Validated)
	}
	if err := themes.VerifySnapshot(ctx.ProjectRoot, nil); err != nil {
		return "", "", "", "", err
	}
	if cfg.Theme == "" {
		return "", "", "", "", nil
	}
	trusted, err := themes.LoadScopedTheme(themes.ProjectScopeForTarget(ctx.WorkingDir, ctx.ProjectRoot), cfg.Theme)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if css, ok := themes.LegacyTokenCSS(cfg.Theme); ok {
				return cfg.Theme, css, "", "", nil
			}
			return "", "", "", "", fmt.Errorf("src/slides.json references unknown user theme %q; check \"blueprint theme list\" or remove \"theme\" from src/slides.json", cfg.Theme)
		}
		return "", "", "", "", err
	}
	return compileSlidesTheme(trusted)
}

func compileSlidesTheme(theme *themes.ValidatedTheme) (string, string, string, string, error) {
	if theme.Metadata.Kind != "" && theme.Metadata.Kind != catalog.KindSlides {
		return "", "", "", "", fmt.Errorf("theme %q targets %s, not slides", theme.ID, theme.Metadata.Kind)
	}
	css, js, err := themes.CompileAssets(theme)
	if err != nil {
		return "", "", "", "", err
	}
	metadata, _ := json.Marshal(theme.Metadata)
	return theme.ID, css, js, string(metadata), nil
}
