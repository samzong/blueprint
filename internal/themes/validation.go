package themes

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/workspace"
)

const maxMetadataBytes = 256 * 1024
const maxThemeDirs = 64
const maxThemeDepth = 16

type ThemeMode string

type ThemeScope string

const (
	ThemeScopeUser    ThemeScope = "user"
	ThemeScopeProject ThemeScope = "project"
)

type Brand struct {
	Name    string `json:"name,omitempty"`
	Tagline string `json:"tagline,omitempty"`
	Logo    string `json:"logo,omitempty"`
}

type ThemeMetadata struct {
	ID           string                 `json:"id,omitempty"`
	Version      string                 `json:"version,omitempty"`
	Kind         catalog.Kind           `json:"kind,omitempty"`
	LegacyPreset string                 `json:"preset,omitempty"`
	Mode         ThemeMode              `json:"mode,omitempty"`
	Description  string                 `json:"description,omitempty"`
	Brand        *Brand                 `json:"brand,omitempty"`
	Palettes     map[string]ModePalette `json:"palettes,omitempty"`
	Invariants   *ThemeInvariants       `json:"-"`
}

type ThemeFile struct {
	RelativePath string `json:"relativePath"`
	Content      []byte `json:"-"`
}

type ValidatedTheme struct {
	ID             string               `json:"id"`
	Directory      string               `json:"directory"`
	SHA256         string               `json:"sha256"`
	Metadata       ThemeMetadata        `json:"metadata"`
	Files          []ThemeFile          `json:"-"`
	BrandAssets    []string             `json:"brandAssets"`
	HasBrandAssets bool                 `json:"hasBrandAssets"`
	HasThemeJSON   bool                 `json:"hasThemeJson"`
	Contrast       *ThemeContrastReport `json:"contrast,omitempty"`
}

type ThemeCheckEntry struct {
	Version        string               `json:"version,omitempty"`
	ID             string               `json:"id"`
	Scope          ThemeScope           `json:"scope,omitempty"`
	Valid          bool                 `json:"valid"`
	Kind           *catalog.Kind        `json:"kind,omitempty"`
	Mode           ThemeMode            `json:"mode,omitempty"`
	Description    string               `json:"description,omitempty"`
	SHA256         *string              `json:"sha256"`
	HasBrandAssets bool                 `json:"hasBrandAssets"`
	HasThemeJSON   bool                 `json:"hasThemeJson"`
	Failures       []string             `json:"failures"`
	Contrast       *ThemeContrastReport `json:"contrast,omitempty"`
}

type EvaluatedTheme struct {
	Check     ThemeCheckEntry
	Validated *ValidatedTheme
}

var themeIDPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$`)

func IsValidThemeID(id string) bool {
	return themeIDPattern.MatchString(id) && id != "default" && id != "none"
}

func AssertValidThemeID(id string) error {
	if !IsValidThemeID(id) {
		return fmt.Errorf("invalid or reserved theme id: use 1 to 64 lowercase letters, digits, or hyphens")
	}
	return nil
}

func decodeObject(data []byte, value any) error {
	if !utf8.Valid(data) || len(bytes.TrimSpace(data)) == 0 || bytes.TrimSpace(data)[0] != '{' {
		return fmt.Errorf("expected a UTF-8 JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return fmt.Errorf("invalid JSON object: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("unexpected data after JSON object")
	}
	return nil
}

func readThemeFiles(root *os.Root, relative string) ([]ThemeFile, error) {
	remaining := int64(maxThemeBytes)
	dirs := 0
	files := []ThemeFile{}
	if err := readThemeFilesBounded(root, relative, 0, &dirs, &remaining, &files); err != nil {
		return nil, err
	}
	return files, nil
}

func readThemeFilesBounded(root *os.Root, relative string, depth int, dirs *int, remaining *int64, files *[]ThemeFile) error {
	if depth > maxThemeDepth {
		return fmt.Errorf("theme exceeds directory depth limit of %d", maxThemeDepth)
	}
	*dirs++
	if *dirs > maxThemeDirs {
		return fmt.Errorf("theme exceeds %d directories", maxThemeDirs)
	}
	directory, err := workspace.OpenDirectory(root, relative)
	if err != nil {
		return err
	}
	file, err := directory.Open(".")
	if err != nil {
		directory.Close()
		return err
	}
	entries, err := file.ReadDir(-1)
	file.Close()
	directory.Close()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := filepath.Join(relative, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s: symbolic links are not allowed", name)
		}
		if entry.IsDir() {
			if strings.EqualFold(entry.Name(), "scripts") || strings.HasPrefix(entry.Name(), ".") {
				return fmt.Errorf("%s: unsupported theme directory", name)
			}
			if name != "assets" && !strings.HasPrefix(filepath.ToSlash(name), "assets/") {
				data, err := workspace.ReadRegularFile(root, "theme.json", maxMetadataBytes)
				var metadata ThemeMetadata
				if err != nil || json.Unmarshal(data, &metadata) != nil || metadata.Brand == nil || !strings.HasPrefix(metadata.Brand.Logo, filepath.ToSlash(name)+"/") {
					return fmt.Errorf("%s: unsupported theme directory", name)
				}
			}
			if err := readThemeFilesBounded(root, name, depth+1, dirs, remaining, files); err != nil {
				return err
			}
			continue
		}
		if len(*files) >= maxThemeFiles {
			return fmt.Errorf("theme exceeds %d files", maxThemeFiles)
		}
		readLimit := *remaining
		if readLimit <= 0 {
			readLimit = 1
		}
		if (name == "THEME.md" || name == "theme.json") && readLimit > maxMetadataBytes {
			readLimit = maxMetadataBytes
		}
		content, err := workspace.ReadRegularFile(root, name, readLimit)
		if err != nil {
			return err
		}
		if int64(len(content)) > *remaining {
			return fmt.Errorf("theme exceeds %d bytes", maxThemeBytes)
		}
		*remaining -= int64(len(content))
		*files = append(*files, ThemeFile{RelativePath: filepath.ToSlash(name), Content: content})
	}
	return nil
}

func themeDigest(files []ThemeFile) string {
	sorted := append([]ThemeFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].RelativePath < sorted[j].RelativePath })
	hash := sha256.New()
	for _, file := range sorted {
		fmt.Fprintf(hash, "%s\x00%d\x00", file.RelativePath, len(file.Content))
		hash.Write(file.Content)
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func safeThemeFile(name string) bool {
	return name != "." && path.Clean(name) == name && filepath.IsLocal(filepath.FromSlash(name)) && !strings.ContainsAny(name, "\\:\x00")
}

func parseMetadata(data []byte) (ThemeMetadata, error) {
	var metadata ThemeMetadata
	if len(data) > maxMetadataBytes {
		return metadata, fmt.Errorf("theme.json exceeds 256 KiB")
	}
	if err := decodeObject(data, &metadata); err != nil {
		return metadata, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return metadata, err
	}
	for key, raw := range fields {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return metadata, fmt.Errorf("theme.json: %s must not be null", key)
		}
	}
	if _, exists := fields["kind"]; exists && !catalog.IsValidKind(string(metadata.Kind)) {
		return metadata, fmt.Errorf("theme.json: kind must be page, slides, or docs")
	}
	if _, exists := fields["preset"]; exists {
		normalized, ok := catalog.NormalizeLegacyPreset(metadata.LegacyPreset)
		if !ok {
			return metadata, fmt.Errorf("theme.json: unsupported preset")
		}
		if metadata.Kind == "" {
			metadata.Kind = normalized
		}
	}
	if _, exists := fields["mode"]; exists && metadata.Mode != "light" && metadata.Mode != "dark" && metadata.Mode != "both" {
		return metadata, fmt.Errorf("theme.json: mode must be light, dark, or both")
	}
	if _, exists := fields["id"]; exists && !IsValidThemeID(metadata.ID) {
		return metadata, fmt.Errorf("theme.json: invalid theme id")
	}
	if _, exists := fields["version"]; exists && !workspace.IsValidSemVer(metadata.Version) {
		return metadata, fmt.Errorf("theme.json: version must follow SemVer 2.0.0")
	}
	if raw, exists := fields["brand"]; exists {
		var brand map[string]json.RawMessage
		if err := json.Unmarshal(raw, &brand); err != nil {
			return metadata, err
		}
		for key, value := range brand {
			var text string
			if err := json.Unmarshal(value, &text); err != nil || strings.TrimSpace(text) == "" {
				return metadata, fmt.Errorf("theme.json: brand.%s must be a non-empty string", key)
			}
		}
		if logo := metadata.Brand.Logo; logo != "" {
			if !safeThemeFile(logo) {
				return metadata, fmt.Errorf("theme.json: brand.logo must stay inside the theme directory")
			}
			for _, part := range strings.Split(logo, "/") {
				if strings.HasPrefix(part, ".") {
					return metadata, fmt.Errorf("theme.json: brand.logo must be a visible file path")
				}
			}
			switch strings.ToLower(path.Ext(logo)) {
			case ".svg", ".png", ".jpg", ".jpeg", ".webp":
			default:
				return metadata, fmt.Errorf("theme.json: unsupported brand.logo file extension")
			}
		}
	}
	if _, exists := fields["palettes"]; exists {
		if len(metadata.Palettes) == 0 {
			return metadata, fmt.Errorf("theme.json: palettes requires light or dark")
		}
		for mode, colors := range metadata.Palettes {
			if mode != "light" && mode != "dark" {
				return metadata, fmt.Errorf("theme.json: unknown palette mode")
			}
			if err := validateModePalette(colors); err != nil {
				return metadata, err
			}
		}
		for _, mode := range []string{"light", "dark"} {
			if metadata.Mode == "both" || string(metadata.Mode) == mode {
				if _, exists := metadata.Palettes[mode]; !exists {
					return metadata, fmt.Errorf("theme.json: mode requires palettes.%s", mode)
				}
			}
		}
	}
	return metadata, nil
}

func validateFiles(files []ThemeFile, id, directory string) (*ValidatedTheme, error) {
	if err := AssertValidThemeID(id); err != nil {
		return nil, err
	}
	contents := map[string][]byte{}
	for _, file := range files {
		if !safeThemeFile(file.RelativePath) {
			return nil, fmt.Errorf("invalid theme file path")
		}
		if _, exists := contents[file.RelativePath]; exists {
			return nil, fmt.Errorf("duplicate theme file path")
		}
		contents[file.RelativePath] = file.Content
	}
	style, exists := contents["THEME.md"]
	if !exists || len(style) > maxMetadataBytes || !utf8.Valid(style) || strings.TrimSpace(string(style)) == "" {
		return nil, fmt.Errorf("THEME.md must contain non-empty UTF-8 text, at most 256 KiB")
	}
	metadata, err := ParseMetadata(contents["theme.json"], style)
	if err != nil {
		return nil, err
	}
	if metadata.ID != "" && metadata.ID != id {
		return nil, fmt.Errorf("theme metadata id %q does not match target %q", metadata.ID, id)
	}
	theme := &ValidatedTheme{ID: id, Directory: directory, Files: files, SHA256: themeDigest(files), Metadata: metadata, BrandAssets: []string{}}
	_, theme.HasThemeJSON = contents["theme.json"]
	if metadata.Brand != nil && metadata.Brand.Logo != "" {
		logo := metadata.Brand.Logo
		if len(contents[logo]) == 0 {
			return nil, fmt.Errorf("theme.json: brand.logo is missing or empty")
		}
		theme.BrandAssets = append(theme.BrandAssets, logo)
		theme.HasBrandAssets = true
	}
	if err := validateAssets(contents, metadata.Brand); err != nil {
		return nil, err
	}
	if len(metadata.Palettes) > 0 {
		var styles []string
		for _, file := range files {
			if strings.HasPrefix(file.RelativePath, "assets/") && strings.EqualFold(path.Ext(file.RelativePath), ".css") {
				styles = append(styles, string(file.Content))
			}
		}
		theme.Contrast = checkPaletteContrasts(metadata.Palettes, string(style), styles...)
		if !theme.Contrast.Pass {
			return theme, fmt.Errorf("%s", strings.Join(theme.Contrast.Failures, "; "))
		}
	}
	return theme, nil
}

func EvaluateThemeDirectory(directory, id string) EvaluatedTheme {
	check := ThemeCheckEntry{ID: id, Failures: []string{}}
	if err := AssertValidThemeID(id); err != nil {
		check.Failures = append(check.Failures, err.Error())
		return EvaluatedTheme{Check: check}
	}
	root, err := workspace.OpenSafeRoot(directory)
	if err != nil {
		check.Failures = append(check.Failures, err.Error())
		return EvaluatedTheme{Check: check}
	}
	defer root.Close()
	files, err := readThemeFiles(root, ".")
	if err != nil {
		check.Failures = append(check.Failures, err.Error())
		return EvaluatedTheme{Check: check}
	}
	theme, err := validateFiles(files, id, directory)
	if theme != nil {
		check.Mode, check.Description, check.Version = theme.Metadata.Mode, theme.Metadata.Description, theme.Metadata.Version
		check.HasBrandAssets, check.HasThemeJSON, check.Contrast = theme.HasBrandAssets, theme.HasThemeJSON, theme.Contrast
		if theme.Metadata.Kind != "" {
			k := theme.Metadata.Kind
			check.Kind = &k
		}
	}
	if err != nil {
		check.Failures = append(check.Failures, err.Error())
		return EvaluatedTheme{Check: check}
	}
	check.Valid, check.SHA256 = true, &theme.SHA256
	return EvaluatedTheme{Check: check, Validated: theme}
}

func ValidateTheme(directory, id string) (*ValidatedTheme, error) {
	evaluation := EvaluateThemeDirectory(directory, id)
	if evaluation.Validated == nil {
		return nil, fmt.Errorf("%s: %s", directory, strings.Join(evaluation.Check.Failures, "; "))
	}
	return evaluation.Validated, nil
}
