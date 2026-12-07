package shell

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
)

func Theme(ctx catalog.BuildContext, cfg Config, preset string) (string, string, string, error) {
	if ctx.NoTheme {
		return "", "", "", nil
	}
	manifest, err := workspace.ReadCompatibleManifest(ctx.ProjectRoot, catalog.PresetID(preset))
	if err != nil {
		return "", "", "", err
	}
	if ctx.ThemeID != "" && cfg.Theme != "" && ctx.ThemeID != cfg.Theme {
		return "", "", "", fmt.Errorf("--theme %q conflicts with src/%s.json theme %q", ctx.ThemeID, preset, cfg.Theme)
	}
	snapshot := filepath.Join(ctx.ProjectRoot, ".blueprint", "theme")
	if manifest != nil && manifest.Theme != nil && (ctx.ThemeID == "" || ctx.ThemeID == manifest.Theme.ID) {
		if cfg.Theme != "" && cfg.Theme != manifest.Theme.ID {
			return "", "", "", fmt.Errorf("src/%s.json theme %q conflicts with recorded Theme snapshot %q; pass --theme or --no-theme", preset, cfg.Theme, manifest.Theme.ID)
		}
		if err := themes.VerifySnapshot(ctx.ProjectRoot, manifest.Theme); err != nil {
			return "", "", "", err
		}
		result := themes.EvaluateThemeDirectory(snapshot, manifest.Theme.ID)
		if result.Validated == nil {
			return "", "", "", fmt.Errorf("theme: %v", result.Check.Failures)
		}
		metadata, _ := json.Marshal(result.Validated.Metadata)
		return manifest.Theme.ID, themes.PaletteTokenCSS(result.Validated.Metadata.Palettes), string(metadata), nil
	}
	if ctx.ThemeID != "" {
		if css, ok := themes.LegacyTokenCSS(ctx.ThemeID); ok {
			return ctx.ThemeID, css, "", nil
		}
		if manifest != nil && manifest.Theme != nil {
			return "", "", "", fmt.Errorf("theme %q requires a verified project snapshot", ctx.ThemeID)
		}
		if _, err := os.Lstat(snapshot); err != nil {
			return "", "", "", fmt.Errorf("theme %q requires a verified project snapshot", ctx.ThemeID)
		}
		result := themes.EvaluateThemeDirectory(snapshot, ctx.ThemeID)
		if result.Validated == nil {
			return "", "", "", fmt.Errorf("theme %q requires a verified project snapshot", ctx.ThemeID)
		}
		metadata, _ := json.Marshal(result.Validated.Metadata)
		return ctx.ThemeID, themes.PaletteTokenCSS(result.Validated.Metadata.Palettes), string(metadata), nil
	}
	if err := themes.VerifySnapshot(ctx.ProjectRoot, nil); err != nil {
		return "", "", "", err
	}
	if cfg.Theme == "" {
		return "", "", "", nil
	}
	if css, ok := themes.LegacyTokenCSS(cfg.Theme); ok {
		return cfg.Theme, css, "", nil
	}
	return cfg.Theme, "", "", nil
}
