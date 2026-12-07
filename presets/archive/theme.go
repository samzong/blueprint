package archive

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
	"golang.org/x/net/html"
)

//go:embed win98.css
var archiveWin98CSS string

func archiveLegacyCSS(id, tokenCSS string) string {
	if id == "win98-web" {
		parts := []string{strings.TrimSpace(archiveWin98CSS)}
		if strings.TrimSpace(tokenCSS) != "" {
			parts = append(parts, strings.TrimSpace(tokenCSS))
		}
		return strings.Join(parts, "\n")
	}
	return strings.TrimSpace(tokenCSS)
}

func resolveCreateTheme(projectRoot string, ctx catalog.BuildContext, cfg archiveConfig) (*themes.ThemePlan, string, string, error) {
	if ctx.NoTheme {
		if ctx.ThemeID != "" {
			return nil, "", "", fmt.Errorf("theme and no-theme cannot be used together")
		}
		return &themes.ThemePlan{RemoveSnapshot: true}, "", "", nil
	}
	manifest, err := workspace.ReadCompatibleManifest(projectRoot, catalog.PresetArchive)
	if err != nil {
		return nil, "", "", err
	}
	if ctx.ThemeID != "" && cfg.Theme != "" && ctx.ThemeID != cfg.Theme {
		return nil, "", "", fmt.Errorf("--theme %q conflicts with src/archive.json theme %q", ctx.ThemeID, cfg.Theme)
	}
	if manifest != nil && manifest.Theme != nil && (ctx.ThemeID == "" || ctx.ThemeID == manifest.Theme.ID) {
		if cfg.Theme != "" && cfg.Theme != manifest.Theme.ID {
			return nil, "", "", fmt.Errorf("src/archive.json theme %q conflicts with recorded Theme snapshot %q; pass --theme or --no-theme", cfg.Theme, manifest.Theme.ID)
		}
		if err := themes.VerifySnapshot(projectRoot, manifest.Theme); err != nil {
			return nil, "", "", err
		}
		snapshot := filepath.Join(projectRoot, ".blueprint", "theme")
		result := themes.EvaluateThemeDirectory(snapshot, manifest.Theme.ID)
		if result.Validated == nil {
			return nil, "", "", fmt.Errorf("theme: %v", result.Check.Failures)
		}
		plan := &themes.ThemePlan{
			AnnouncedThemeID: manifest.Theme.ID,
			ExistingProject:  true,
			PreservedTheme:   manifest.Theme,
			ThemeRecord:      manifest.Theme,
		}
		return plan, manifest.Theme.ID, themes.PaletteTokenCSS(result.Validated.Metadata.Palettes), nil
	}
	plan, err := themes.ResolveThemePlan(projectRoot, catalog.PresetArchive, ctx.ThemeID, ctx.NoTheme)
	if err != nil {
		return nil, "", "", err
	}
	if plan.ValidatedTheme != nil {
		if cfg.Theme != "" && plan.ValidatedTheme.ID != cfg.Theme {
			return nil, "", "", fmt.Errorf("--theme %q conflicts with src/archive.json theme %q", plan.ValidatedTheme.ID, cfg.Theme)
		}
		return plan, plan.ValidatedTheme.ID, themes.PaletteTokenCSS(plan.ValidatedTheme.Metadata.Palettes), nil
	}
	if plan.AnnouncedThemeID != "" {
		return plan, plan.AnnouncedThemeID, archiveLegacyCSS(plan.AnnouncedThemeID, plan.TokenCSS), nil
	}
	if err := themes.VerifySnapshot(projectRoot, nil); err != nil {
		return nil, "", "", err
	}
	if cfg.Theme != "" {
		if css, ok := themes.LegacyTokenCSS(cfg.Theme); ok {
			return plan, cfg.Theme, archiveLegacyCSS(cfg.Theme, css), nil
		}
		return plan, cfg.Theme, "", nil
	}
	prev, err := readLegacyThemeFromIndexHTML(projectRoot)
	if err != nil {
		return nil, "", "", err
	}
	if prev != "" {
		css, _ := themes.LegacyTokenCSS(prev)
		return plan, prev, archiveLegacyCSS(prev, css), nil
	}
	return plan, "", "", nil
}

func resolveStageTheme(projectRoot string, ctx catalog.BuildContext, cfg archiveConfig) (string, string, error) {
	if ctx.NoTheme {
		return "", "", nil
	}
	manifest, err := workspace.ReadCompatibleManifest(projectRoot, catalog.PresetArchive)
	if err != nil {
		return "", "", err
	}
	if ctx.ThemeID != "" && cfg.Theme != "" && ctx.ThemeID != cfg.Theme {
		return "", "", fmt.Errorf("--theme %q conflicts with src/archive.json theme %q", ctx.ThemeID, cfg.Theme)
	}
	snapshot := filepath.Join(projectRoot, ".blueprint", "theme")
	if manifest != nil && manifest.Theme != nil && (ctx.ThemeID == "" || ctx.ThemeID == manifest.Theme.ID) {
		if cfg.Theme != "" && cfg.Theme != manifest.Theme.ID {
			return "", "", fmt.Errorf("src/archive.json theme %q conflicts with recorded Theme snapshot %q; pass --theme or --no-theme", cfg.Theme, manifest.Theme.ID)
		}
		if err := themes.VerifySnapshot(projectRoot, manifest.Theme); err != nil {
			return "", "", err
		}
		result := themes.EvaluateThemeDirectory(snapshot, manifest.Theme.ID)
		if result.Validated == nil {
			return "", "", fmt.Errorf("theme: %v", result.Check.Failures)
		}
		return manifest.Theme.ID, themes.PaletteTokenCSS(result.Validated.Metadata.Palettes), nil
	}
	if ctx.ThemeID != "" {
		if css, ok := themes.LegacyTokenCSS(ctx.ThemeID); ok {
			return ctx.ThemeID, archiveLegacyCSS(ctx.ThemeID, css), nil
		}
		if manifest != nil && manifest.Theme != nil {
			return "", "", fmt.Errorf("theme %q requires a verified project snapshot", ctx.ThemeID)
		}
		if _, err := os.Lstat(snapshot); err != nil {
			return "", "", fmt.Errorf("theme %q requires a verified project snapshot", ctx.ThemeID)
		}
		result := themes.EvaluateThemeDirectory(snapshot, ctx.ThemeID)
		if result.Validated == nil {
			return "", "", fmt.Errorf("theme %q requires a verified project snapshot", ctx.ThemeID)
		}
		return ctx.ThemeID, themes.PaletteTokenCSS(result.Validated.Metadata.Palettes), nil
	}
	if err := themes.VerifySnapshot(projectRoot, nil); err != nil {
		return "", "", err
	}
	if cfg.Theme != "" {
		if css, ok := themes.LegacyTokenCSS(cfg.Theme); ok {
			return cfg.Theme, archiveLegacyCSS(cfg.Theme, css), nil
		}
		return cfg.Theme, "", nil
	}
	prev, err := readLegacyThemeFromIndexHTML(projectRoot)
	if err != nil {
		return "", "", err
	}
	if prev != "" {
		css, _ := themes.LegacyTokenCSS(prev)
		return prev, archiveLegacyCSS(prev, css), nil
	}
	return "", "", nil
}

func readLegacyThemeFromIndexHTML(projectRoot string) (string, error) {
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	data, err := workspace.ReadRegularFile(root, "index.html", 0)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	z := html.NewTokenizer(bytes.NewReader(data))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt == html.StartTagToken {
			t := z.Token()
			if strings.EqualFold(t.Data, "html") {
				for _, attr := range t.Attr {
					if strings.EqualFold(attr.Key, "data-blueprint-theme") {
						if workspace.IsLegacyBuiltInTheme(attr.Val) {
							return attr.Val, nil
						}
						return "", nil
					}
				}
				return "", nil
			}
		}
	}
	return "", nil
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
