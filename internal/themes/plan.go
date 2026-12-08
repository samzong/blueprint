package themes

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/workspace"
)

type ThemePlan struct {
	AnnouncedThemeID string              `json:"announcedThemeId,omitempty"`
	SkippedDefaultID string              `json:"skippedDefaultId,omitempty"`
	ExistingProject  bool                `json:"existingProject"`
	PreservedTheme   *workspace.ThemeRef `json:"preservedTheme,omitempty"`
	RemoveSnapshot   bool                `json:"removeSnapshot"`
	ThemeRecord      *workspace.ThemeRef `json:"themeRecord,omitempty"`
	ValidatedTheme   *ValidatedTheme     `json:"-"`
	TokenCSS         string              `json:"tokenCss,omitempty"`
}

func ResolveThemePlan(projectRoot string, kind catalog.Kind, themeFlag string, noTheme bool) (*ThemePlan, error) {
	return ResolveThemePlanIn("", projectRoot, kind, themeFlag, noTheme)
}

func ResolveThemePlanIn(workingDir, projectRoot string, kind catalog.Kind, themeFlag string, noTheme bool) (*ThemePlan, error) {
	if noTheme && themeFlag != "" {
		return nil, fmt.Errorf("theme and no-theme cannot be used together")
	}
	existing, err := workspace.ReadManifest(projectRoot)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if existing != nil && existing.Kind != kind {
		return nil, fmt.Errorf("%s: kind is %s, not %s", workspace.ManifestFilename, existing.Kind, kind)
	}
	plan := &ThemePlan{ExistingProject: existing != nil}
	if noTheme {
		plan.RemoveSnapshot = true
		return plan, nil
	}
	id := themeFlag
	if id == "" && existing != nil {
		if err := VerifySnapshot(projectRoot, existing.Theme); err != nil {
			return nil, err
		}
		plan.PreservedTheme, plan.ThemeRecord = existing.Theme, existing.Theme
		if existing.Theme != nil {
			plan.AnnouncedThemeID = existing.Theme.ID
		}
		return plan, nil
	}
	fromDefault := false
	if id == "" {
		config, err := ReadUserConfig()
		if err != nil {
			return nil, err
		}
		if config.Defaults != nil && config.Defaults.HTML != "" {
			id = config.Defaults.HTML
			fromDefault = true
		}
	}
	if id == "" {
		return plan, nil
	}
	var theme *ValidatedTheme
	var loadErr error
	if fromDefault {
		theme, loadErr = LoadTrustedTheme(id)
	} else {
		theme, loadErr = LoadScopedTheme(ProjectScopeForTarget(workingDir, projectRoot), id)
	}
	err = loadErr
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if css, legacy := LegacyTokenCSS(id); legacy {
				if fromDefault && kind != catalog.KindPage {
					plan.SkippedDefaultID = id
					return plan, nil
				}
				plan.AnnouncedThemeID = id
				plan.TokenCSS = css
				plan.RemoveSnapshot = true
				return plan, nil
			}
		}
		return nil, fmt.Errorf("%w; clear the default theme or pass --no-theme", err)
	}
	if theme.Metadata.Kind != "" && theme.Metadata.Kind != kind {
		if fromDefault {
			plan.SkippedDefaultID = id
			return plan, nil
		}
		return nil, fmt.Errorf("theme targets %s, not %s", theme.Metadata.Kind, kind)
	}
	plan.AnnouncedThemeID = theme.ID
	plan.ValidatedTheme = theme
	plan.ThemeRecord = &workspace.ThemeRef{ID: theme.ID, SHA256: theme.SHA256, Version: theme.Metadata.Version}
	return plan, nil
}
