package themes

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/samzong/blueprint/internal/workspace"
)

type ThemeDefaults struct {
	HTML string `json:"html,omitempty"`
}

type UserConfig struct {
	ThemesDir string         `json:"themesDir,omitempty"`
	Browser   string         `json:"browser,omitempty"`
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
	Version        *string    `json:"version"`
	Default        bool       `json:"default"`
	Description    *string    `json:"description"`
	Error          string     `json:"error,omitempty"`
	HasBrandAssets bool       `json:"hasBrandAssets"`
	HasThemeJSON   bool       `json:"hasThemeJson"`
	ID             string     `json:"id"`
	Scope          ThemeScope `json:"scope,omitempty"`
	Mode           *string    `json:"mode"`
	Kind           *string    `json:"kind,omitempty"`
	SHA256         *string    `json:"sha256"`
	Valid          bool       `json:"valid"`
}

type ThemeCheckReport struct {
	Pass   bool              `json:"pass"`
	Themes []ThemeCheckEntry `json:"themes"`
}

func ConfigRootDirFromEnv(getenv func(string) string) string {
	if getenv == nil {
		return ConfigRootDir()
	}
	if dir := strings.TrimSpace(getenv("BLUEPRINT_CONFIG_DIR")); dir != "" {
		absolute, _ := filepath.Abs(dir)
		return absolute
	}
	dir := strings.TrimSpace(getenv("XDG_CONFIG_HOME"))
	if dir == "" {
		home := strings.TrimSpace(getenv("HOME"))
		if home == "" && runtime.GOOS == "windows" {
			home = strings.TrimSpace(getenv("USERPROFILE"))
		}
		if home == "" {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	absolute, _ := filepath.Abs(dir)
	return filepath.Join(absolute, "blueprint")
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

func openConfigDir(configDir string, create bool) (*os.Root, error) {
	if strings.TrimSpace(configDir) == "" {
		return nil, fs.ErrNotExist
	}
	root, err := workspace.OpenSafeRoot(configDir)
	if errors.Is(err, fs.ErrNotExist) && create {
		if err := os.MkdirAll(configDir, 0755); err != nil {
			return nil, err
		}
		return workspace.OpenSafeRoot(configDir)
	}
	return root, err
}

func openConfig(create bool) (*os.Root, error) {
	return openConfigDir(ConfigRootDir(), create)
}

func ReadUserConfig() (*UserConfig, error) {
	config, _, err := readUserConfig(true)
	return config, err
}

func readUserConfig(validateThemesDir bool) (*UserConfig, bool, error) {
	return readUserConfigFromDir(ConfigRootDir(), validateThemesDir)
}

func readUserConfigFromDir(configDir string, validateThemesDir bool) (*UserConfig, bool, error) {
	root, err := openConfigDir(configDir, false)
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
		if key != "themesDir" && key != "defaults" && key != "browser" {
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
	if rawBrowser, hasBrowser := fields["browser"]; hasBrowser {
		if strings.TrimSpace(string(rawBrowser)) == "null" || strings.TrimSpace(config.Browser) == "" {
			return nil, hasThemesDir, fmt.Errorf("config.json: browser must be a non-empty string")
		}
		if strings.ContainsAny(config.Browser, "\x00\r\n") {
			return nil, hasThemesDir, fmt.Errorf("config.json: browser contains invalid characters")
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

func ConfiguredBrowserFromEnv(getenv func(string) string) (string, error) {
	configDir := ConfigRootDirFromEnv(getenv)
	if configDir == "" {
		return "", nil
	}
	config, _, err := readUserConfigFromDir(configDir, false)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(config.Browser), nil
}

func SetConfiguredBrowser(resolvedPath string) error {
	trimmed := strings.TrimSpace(resolvedPath)
	if trimmed == "" {
		return fmt.Errorf("browser path must not be empty")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") {
		return fmt.Errorf("browser path contains invalid characters")
	}
	config, _, err := readUserConfig(false)
	if err != nil {
		return err
	}
	config.Browser = trimmed
	return writeUserConfig(config)
}

func ClearConfiguredBrowser() error {
	config, _, err := readUserConfig(false)
	if err != nil || config.Browser == "" {
		return err
	}
	config.Browser = ""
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
	return loadThemeFromStore(store, themesDir, id)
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
	return CheckThemes("", ids...)
}

func ListUserThemes() ([]ThemeListEntry, error) {
	return ListThemes("")
}
