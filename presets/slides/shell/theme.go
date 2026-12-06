package shell

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
)

func Theme(ctx catalog.BuildContext, cfg Config, preset string) (string, string, string, error) {
	if ctx.NoTheme {
		return "", "", "", nil
	}
	id := ctx.ThemeID
	if id == "" {
		id = cfg.Theme
	}
	if css, ok := themes.LegacyTokenCSS(id); ok {
		return id, css, "", nil
	}
	snapshot := filepath.Join(ctx.ProjectRoot, ".blueprint", "theme")
	manifest, err := workspace.ReadCompatibleManifest(ctx.ProjectRoot, catalog.PresetID(preset))
	if err != nil {
		return "", "", "", err
	}
	if manifest != nil && manifest.Theme != nil {
		if err := themes.VerifySnapshot(ctx.ProjectRoot, manifest.Theme); err != nil {
			return "", "", "", err
		}
		if id == "" {
			id = manifest.Theme.ID
		}
	}
	if _, err := os.Lstat(snapshot); os.IsNotExist(err) {
		if id == "" {
			return "", "", "", nil
		}
		directory := filepath.Join(themes.ThemesRootDir(), id)
		if !themes.IsValidThemeID(id) {
			return id, "", "", nil
		}
		if _, err := os.Lstat(directory); os.IsNotExist(err) {
			return id, "", "", nil
		}
		snapshot = directory
	} else if err != nil {
		return "", "", "", err
	}
	result := themes.EvaluateThemeDirectory(snapshot, id)
	if result.Validated == nil {
		return "", "", "", fmt.Errorf("theme: %v", result.Check.Failures)
	}
	metadata, _ := json.Marshal(result.Validated.Metadata)
	var css strings.Builder
	modes := []string{"light", "dark"}
	for _, mode := range modes {
		palette, ok := result.Validated.Metadata.Palettes[mode]
		if !ok {
			continue
		}
		selector := ":where(:root)"
		if mode == "dark" {
			css.WriteString("@media(prefers-color-scheme:dark){")
		}
		css.WriteString(selector + "{")
		values := map[string]string{}
		for _, group := range []map[string]string{palette.Surfaces, palette.Text, palette.Marks} {
			for key, value := range group {
				values[key] = value
			}
		}
		for _, role := range []string{"bg", "surface", "fg", "muted", "border", "accent"} {
			if value, ok := values[role]; ok {
				if _, explicit := values["bp-"+role]; !explicit {
					values["bp-"+role] = value
				}
			}
		}
		for role, fallback := range map[string]string{"surface": "bg", "muted": "fg", "border": "fg"} {
			if _, explicit := values["bp-"+role]; !explicit {
				if value, ok := values["bp-"+fallback]; ok {
					values["bp-"+role] = value
				}
			}
		}
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			css.WriteString("--" + key + ":" + values[key] + ";")
		}
		css.WriteString("}")
		if mode == "dark" {
			css.WriteString("}")
		}
	}
	return id, css.String(), string(metadata), nil
}
