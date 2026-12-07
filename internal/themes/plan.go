package themes

import (
	"fmt"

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

func ResolveThemePlan(projectRoot string, preset catalog.PresetID, themeFlag string, noTheme bool) (*ThemePlan, error) {
	if noTheme && themeFlag != "" {
		return nil, fmt.Errorf("theme and no-theme cannot be used together")
	}
	if !workspace.IsVisualPreset(preset) {
		if themeFlag != "" {
			return nil, fmt.Errorf("themes require a visual Preset")
		}
		return &ThemePlan{}, nil
	}
	existing, err := workspace.ReadCompatibleManifest(projectRoot, preset)
	if err != nil {
		return nil, err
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
	if css, legacy := LegacyTokenCSS(id); legacy {
		if fromDefault && preset != catalog.PresetHTML {
			plan.SkippedDefaultID = id
			return plan, nil
		}
		plan.AnnouncedThemeID = id
		plan.TokenCSS, plan.RemoveSnapshot = css, true
		return plan, nil
	}
	theme, err := trustedTheme(id)
	if err != nil {
		return nil, fmt.Errorf("%w; clear the default theme or pass --no-theme", err)
	}
	if theme.Metadata.Preset != "" && theme.Metadata.Preset != preset {
		if fromDefault {
			plan.SkippedDefaultID = id
			return plan, nil
		}
		return nil, fmt.Errorf("theme targets %s, not %s", theme.Metadata.Preset, preset)
	}
	plan.AnnouncedThemeID = theme.ID
	plan.ValidatedTheme = theme
	plan.ThemeRecord = &workspace.ThemeRef{ID: theme.ID, SHA256: theme.SHA256}
	return plan, nil
}
