package themes

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samzong/blueprint/internal/workspace"
)

type ThemeDefaults struct {
	HTML string `json:"html,omitempty"`
}

type UserConfig struct {
	Defaults *ThemeDefaults `json:"defaults,omitempty"`
}

type ThemeListEntry struct {
	Version        *string `json:"version"`
	Default        bool    `json:"default"`
	Description    *string `json:"description"`
	Error          string  `json:"error,omitempty"`
	HasBrandAssets bool    `json:"hasBrandAssets"`
	HasThemeJSON   bool    `json:"hasThemeJson"`
	ID             string  `json:"id"`
	Mode           *string `json:"mode"`
	Kind           *string `json:"kind,omitempty"`
	SHA256         *string `json:"sha256"`
	Valid          bool    `json:"valid"`
}

type ThemeCheckReport struct {
	Pass   bool              `json:"pass"`
	Themes []ThemeCheckEntry `json:"themes"`
}

func ConfigRootDir() string {
	if dir := strings.TrimSpace(os.Getenv("BLUEPRINT_CONFIG_DIR")); dir != "" {
		absolute, _ := filepath.Abs(dir)
		return absolute
	}
	dir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	absolute, _ := filepath.Abs(dir)
	return filepath.Join(absolute, "blueprint")
}

func ThemesRootDir() string  { return filepath.Join(ConfigRootDir(), "themes") }
func UserConfigFile() string { return filepath.Join(ConfigRootDir(), "config.json") }

func openConfig(create bool) (*os.Root, error) {
	root, err := workspace.OpenSafeRoot(ConfigRootDir())
	if errors.Is(err, fs.ErrNotExist) && create {
		if err := os.MkdirAll(ConfigRootDir(), 0755); err != nil {
			return nil, err
		}
		return workspace.OpenSafeRoot(ConfigRootDir())
	}
	return root, err
}

func ReadUserConfig() (*UserConfig, error) {
	root, err := openConfig(false)
	if errors.Is(err, fs.ErrNotExist) {
		return &UserConfig{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := workspace.ReadRegularFile(root, "config.json", maxMetadataBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return &UserConfig{}, nil
	}
	if err != nil {
		return nil, err
	}
	var config UserConfig
	if err := decodeObject(data, &config); err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if raw, exists := fields["defaults"]; exists {
		if config.Defaults == nil {
			return nil, fmt.Errorf("config.json: defaults must be an object")
		}
		var defaults map[string]json.RawMessage
		if err := json.Unmarshal(raw, &defaults); err != nil {
			return nil, err
		}
		if _, exists := defaults["html"]; exists && config.Defaults.HTML == "" {
			return nil, fmt.Errorf("config.json: default theme id must not be empty")
		}
	}
	if config.Defaults != nil && config.Defaults.HTML != "" && !IsValidThemeID(config.Defaults.HTML) {
		return nil, fmt.Errorf("config.json: invalid default theme id")
	}
	return &config, nil
}

func writeUserConfig(config *UserConfig) error {
	root, err := openConfig(true)
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	return workspace.AtomicWrite(root, "config.json", append(data, '\n'), 0644)
}

func trustedThemesRoot() (*os.Root, error) {
	root, err := openConfig(false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.OpenDirectory(root, "themes")
}

func LoadTrustedTheme(id string) (*ValidatedTheme, error) {
	if err := AssertValidThemeID(id); err != nil {
		return nil, err
	}
	store, err := trustedThemesRoot()
	if err != nil {
		return nil, err
	}
	defer store.Close()
	root, err := workspace.OpenDirectory(store, id)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files, err := readThemeFiles(root, ".")
	if err != nil {
		return nil, err
	}
	validated, err := validateFiles(files, id, filepath.Join(ThemesRootDir(), id))
	if err != nil {
		return nil, err
	}
	return validated, nil
}

func SetDefaultTheme(id string) (*ValidatedTheme, error) {
	theme, err := LoadTrustedTheme(id)
	if err != nil {
		return nil, err
	}
	config, err := ReadUserConfig()
	if err != nil {
		return nil, err
	}
	config.Defaults = &ThemeDefaults{HTML: id}
	if err := writeUserConfig(config); err != nil {
		return nil, err
	}
	return theme, nil
}

func ClearDefaultTheme() error {
	config, err := ReadUserConfig()
	if err != nil || config.Defaults == nil {
		return err
	}
	config.Defaults = nil
	return writeUserConfig(config)
}

func CheckUserThemes(ids ...string) (*ThemeCheckReport, error) {
	if len(ids) > 1 {
		return nil, fmt.Errorf("expected at most one theme id")
	}
	root, err := trustedThemesRoot()
	if errors.Is(err, fs.ErrNotExist) && len(ids) == 0 {
		return &ThemeCheckReport{Pass: true, Themes: []ThemeCheckEntry{}}, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	names := ids
	if len(ids) == 0 {
		file, err := root.Open(".")
		if err != nil {
			return nil, err
		}
		entries, err := file.ReadDir(-1)
		file.Close()
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Name() == ".DS_Store" && entry.Type().IsRegular() {
				continue
			}
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	report := &ThemeCheckReport{Pass: true, Themes: []ThemeCheckEntry{}}
	for _, id := range names {
		check := ThemeCheckEntry{ID: id, Failures: []string{}}
		validated, err := LoadTrustedTheme(id)
		if err != nil {
			check.Failures = append(check.Failures, err.Error())
			report.Pass = false
		} else {
			check.Valid, check.SHA256 = true, &validated.SHA256
			check.Mode, check.Description, check.Contrast, check.Version = validated.Metadata.Mode, validated.Metadata.Description, validated.Contrast, validated.Metadata.Version
			check.HasBrandAssets, check.HasThemeJSON = validated.HasBrandAssets, validated.HasThemeJSON
			if validated.Metadata.Kind != "" {
				k := validated.Metadata.Kind
				check.Kind = &k
			}
		}
		report.Themes = append(report.Themes, check)
	}
	return report, nil
}

func ListUserThemes() ([]ThemeListEntry, error) {
	config, err := ReadUserConfig()
	if err != nil {
		return nil, err
	}
	report, err := CheckUserThemes()
	if err != nil {
		return nil, err
	}
	entries := []ThemeListEntry{}
	for _, check := range report.Themes {
		entry := ThemeListEntry{ID: check.ID, Valid: check.Valid, SHA256: check.SHA256, HasBrandAssets: check.HasBrandAssets, HasThemeJSON: check.HasThemeJSON, Error: strings.Join(check.Failures, "; ")}
		entry.Default = config.Defaults != nil && config.Defaults.HTML == check.ID
		if check.Version != "" {
			entry.Version = &check.Version
		}
		if check.Description != "" {
			entry.Description = &check.Description
		}
		if check.Mode != "" {
			mode := string(check.Mode)
			entry.Mode = &mode
		}
		if check.Kind != nil {
			k := string(*check.Kind)
			entry.Kind = &k
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
