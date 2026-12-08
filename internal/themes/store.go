package themes

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/samzong/blueprint/internal/workspace"
)

type ThemeDefaults struct {
	HTML string `json:"html,omitempty"`
}

type UserConfig struct {
	ThemesDir string         `json:"themesDir,omitempty"`
	Defaults  *ThemeDefaults `json:"defaults,omitempty"`
}

type ThemeDirSource string

const (
	ThemeDirSourceDefault ThemeDirSource = "default"
	ThemeDirSourceConfig  ThemeDirSource = "config"
	ThemeDirSourceEnv     ThemeDirSource = "env"
)

type ThemeDirInfo struct {
	Directory  string         `json:"directory"`
	Source     ThemeDirSource `json:"source"`
	Configured string         `json:"configured,omitempty"`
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

func DefaultThemesDir() string { return filepath.Join(ConfigRootDir(), "themes") }

func ThemesRootDir() string {
	if dir, err := ResolveThemesDir(); err == nil {
		return dir
	}
	return DefaultThemesDir()
}

func UserConfigFile() string { return filepath.Join(ConfigRootDir(), "config.json") }

func expandHomePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("themes directory must not be empty")
	}
	if trimmed == "~" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return "", fmt.Errorf("cannot resolve home directory")
		}
		return filepath.Clean(home), nil
	}
	if strings.HasPrefix(trimmed, "~/") || (runtime.GOOS == "windows" && strings.HasPrefix(trimmed, "~\\")) {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return "", fmt.Errorf("cannot resolve home directory")
		}
		return filepath.Join(home, trimmed[2:]), nil
	}
	if strings.HasPrefix(trimmed, "~") {
		return "", fmt.Errorf("themes directory cannot expand user prefix %q", trimmed)
	}
	return trimmed, nil
}

func ExpandThemesPath(raw, cwd string) (string, error) {
	expanded, err := expandHomePath(raw)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(expanded) {
		return filepath.Clean(expanded), nil
	}
	return filepath.Clean(filepath.Join(cwd, expanded)), nil
}

func canonicalizePath(path string) (string, string) {
	clean := filepath.Clean(path)
	cur := clean
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			if len(tail) == 0 {
				return resolved, ""
			}
			for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
				tail[i], tail[j] = tail[j], tail[i]
			}
			return resolved, filepath.Join(tail...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean, ""
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func equalPathString(x, y string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(x, y)
	}
	return x == y
}

func sameDirPath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	cleanA, cleanB := filepath.Clean(absA), filepath.Clean(absB)
	if equalPathString(cleanA, cleanB) {
		return true
	}
	if infoA, err1 := os.Stat(cleanA); err1 == nil {
		if infoB, err2 := os.Stat(cleanB); err2 == nil && os.SameFile(infoA, infoB) {
			return true
		}
	}
	baseA, tailA := canonicalizePath(cleanA)
	baseB, tailB := canonicalizePath(cleanB)
	fullA, fullB := filepath.Join(baseA, tailA), filepath.Join(baseB, tailB)
	if equalPathString(fullA, fullB) {
		return true
	}
	if equalPathString(tailA, tailB) {
		if infoA, err1 := os.Stat(baseA); err1 == nil {
			if infoB, err2 := os.Stat(baseB); err2 == nil && os.SameFile(infoA, infoB) {
				return true
			}
		}
	}
	return false
}

func validateThemesDirPath(abs string) error {
	clean := filepath.Clean(abs)
	if !filepath.IsAbs(clean) {
		return fmt.Errorf("themes directory must be an absolute path")
	}
	if filepath.Dir(clean) == clean {
		return fmt.Errorf("%s: broad system or personal directory cannot be a themes directory", abs)
	}
	if sameDirPath(clean, ConfigRootDir()) {
		return fmt.Errorf("%s: themes directory must not equal the configuration root directory", abs)
	}
	blocked := []string{os.TempDir()}
	if runtime.GOOS != "windows" {
		blocked = append(blocked, "/tmp")
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		blocked = append(blocked, home, filepath.Join(home, "Downloads"), filepath.Join(home, "Desktop"), filepath.Join(home, "Documents"))
	}
	for _, candidate := range blocked {
		if sameDirPath(clean, candidate) {
			return fmt.Errorf("%s: broad system or personal directory cannot be a themes directory", abs)
		}
	}
	return nil
}

func validateThemesDirAncestor(abs string) error {
	cur := filepath.Clean(abs)
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s: expected a real directory", cur)
			}
			return nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return err
		}
		cur = parent
	}
}

func resolveConfigThemesDir(raw string) (string, error) {
	expanded, err := expandHomePath(raw)
	if err != nil {
		return "", fmt.Errorf("config.json: %w", err)
	}
	if !filepath.IsAbs(expanded) {
		return "", fmt.Errorf("config.json: themesDir must be an absolute path or start with ~/")
	}
	clean := filepath.Clean(expanded)
	if err := validateThemesDirPath(clean); err != nil {
		return "", fmt.Errorf("config.json: %w", err)
	}
	return clean, nil
}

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
	config, _, err := readUserConfig(true)
	return config, err
}

func readUserConfig(validateThemesDir bool) (*UserConfig, bool, error) {
	root, err := openConfig(false)
	if errors.Is(err, fs.ErrNotExist) {
		return &UserConfig{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	data, err := workspace.ReadRegularFile(root, "config.json", maxMetadataBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return &UserConfig{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var config UserConfig
	if err := decodeObject(data, &config); err != nil {
		return nil, false, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, false, err
	}
	for key := range fields {
		if key != "themesDir" && key != "defaults" {
			return nil, false, fmt.Errorf("config.json: unknown field %q", key)
		}
	}
	rawThemes, hasThemesDir := fields["themesDir"]
	if hasThemesDir && validateThemesDir {
		if strings.TrimSpace(string(rawThemes)) == "null" || strings.TrimSpace(config.ThemesDir) == "" {
			return nil, true, fmt.Errorf("config.json: themesDir must be a non-empty string")
		}
		if _, err := resolveConfigThemesDir(config.ThemesDir); err != nil {
			return nil, true, err
		}
	}
	if raw, exists := fields["defaults"]; exists {
		if config.Defaults == nil {
			return nil, hasThemesDir, fmt.Errorf("config.json: defaults must be an object")
		}
		var defaults map[string]json.RawMessage
		if err := json.Unmarshal(raw, &defaults); err != nil {
			return nil, hasThemesDir, err
		}
		if _, exists := defaults["html"]; exists && config.Defaults.HTML == "" {
			return nil, hasThemesDir, fmt.Errorf("config.json: default theme id must not be empty")
		}
	}
	if config.Defaults != nil && config.Defaults.HTML != "" && !IsValidThemeID(config.Defaults.HTML) {
		return nil, hasThemesDir, fmt.Errorf("config.json: invalid default theme id")
	}
	return &config, hasThemesDir, nil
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

func ResolveThemesDirInfo() (ThemeDirInfo, error) {
	if raw := strings.TrimSpace(os.Getenv("BLUEPRINT_THEMES_DIR")); raw != "" {
		expanded, err := expandHomePath(raw)
		if err != nil {
			return ThemeDirInfo{}, err
		}
		abs, err := filepath.Abs(expanded)
		if err != nil {
			return ThemeDirInfo{}, err
		}
		clean := filepath.Clean(abs)
		if err := validateThemesDirPath(clean); err != nil {
			return ThemeDirInfo{}, err
		}
		configured := ""
		if config, cfgErr := ReadUserConfig(); cfgErr == nil && config.ThemesDir != "" {
			if resolved, resErr := resolveConfigThemesDir(config.ThemesDir); resErr == nil {
				configured = resolved
			}
		}
		return ThemeDirInfo{Directory: clean, Source: ThemeDirSourceEnv, Configured: configured}, nil
	}
	config, err := ReadUserConfig()
	if err != nil {
		return ThemeDirInfo{}, err
	}
	if config.ThemesDir != "" {
		resolved, err := resolveConfigThemesDir(config.ThemesDir)
		if err != nil {
			return ThemeDirInfo{}, err
		}
		return ThemeDirInfo{Directory: resolved, Source: ThemeDirSourceConfig, Configured: resolved}, nil
	}
	return ThemeDirInfo{Directory: DefaultThemesDir(), Source: ThemeDirSourceDefault}, nil
}

func ResolveThemesDir() (string, error) {
	info, err := ResolveThemesDirInfo()
	if err != nil {
		return "", err
	}
	return info.Directory, nil
}

func SetThemesDir(dir string) (string, error) {
	expanded, err := expandHomePath(dir)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(abs)
	if err := validateThemesDirPath(clean); err != nil {
		return "", err
	}
	if err := validateThemesDirAncestor(clean); err != nil {
		return "", err
	}
	config, _, err := readUserConfig(false)
	if err != nil {
		return "", err
	}
	config.ThemesDir = clean
	if err := writeUserConfig(config); err != nil {
		return "", err
	}
	return clean, nil
}

func ClearThemesDir() error {
	config, hasField, err := readUserConfig(false)
	if err != nil || (!hasField && config.ThemesDir == "") {
		return err
	}
	config.ThemesDir = ""
	return writeUserConfig(config)
}

func openOrCreateSafeRoot(dir string) (*os.Root, error) {
	clean := filepath.Clean(dir)
	ancestor := clean
	for {
		_, err := os.Lstat(ancestor)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return nil, err
		}
		ancestor = parent
	}
	ancestorRoot, err := workspace.OpenSafeRoot(ancestor)
	if err != nil {
		return nil, err
	}
	if ancestor == clean {
		return ancestorRoot, nil
	}
	rel, err := filepath.Rel(ancestor, clean)
	if err != nil {
		ancestorRoot.Close()
		return nil, err
	}
	if err := ancestorRoot.MkdirAll(rel, 0755); err != nil {
		ancestorRoot.Close()
		return nil, err
	}
	targetRoot, err := workspace.OpenDirectory(ancestorRoot, rel)
	ancestorRoot.Close()
	if err != nil {
		return nil, err
	}
	return targetRoot, nil
}

func openThemesRoot(create bool) (*os.Root, string, error) {
	info, err := ResolveThemesDirInfo()
	if err != nil {
		return nil, "", err
	}
	if info.Source == ThemeDirSourceDefault {
		root, err := openConfig(create)
		if err != nil {
			return nil, "", err
		}
		defer root.Close()
		if create {
			if err := root.Mkdir("themes", 0755); err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, "", err
			}
		}
		store, err := workspace.OpenDirectory(root, "themes")
		if err != nil {
			return nil, "", err
		}
		return store, info.Directory, nil
	}
	if create {
		store, err := openOrCreateSafeRoot(info.Directory)
		if err != nil {
			return nil, "", err
		}
		return store, info.Directory, nil
	}
	store, err := workspace.OpenSafeRoot(info.Directory)
	if err != nil {
		return nil, "", err
	}
	return store, info.Directory, nil
}

func trustedThemesRoot() (*os.Root, string, error) {
	return openThemesRoot(false)
}

func LoadTrustedTheme(id string) (*ValidatedTheme, error) {
	if err := AssertValidThemeID(id); err != nil {
		return nil, err
	}
	store, themesDir, err := trustedThemesRoot()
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
	validated, err := validateFiles(files, id, filepath.Join(themesDir, id))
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
	root, _, err := trustedThemesRoot()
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
