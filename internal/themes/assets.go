package themes

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/samzong/blueprint/internal/htmlkit"
)

func allowedAsset(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".css", ".js", ".mjs", ".svg", ".png", ".jpg", ".jpeg", ".webp", ".avif", ".gif", ".woff2":
		return true
	}
	return false
}

func validateAssets(contents map[string][]byte, brand *Brand) error {
	for name, content := range contents {
		if name == "THEME.md" || name == "theme.json" {
			continue
		}
		for _, segment := range strings.Split(name, "/") {
			if strings.HasPrefix(segment, ".") || strings.EqualFold(segment, "scripts") {
				return fmt.Errorf("%s: hidden paths and scripts are not allowed in Themes", name)
			}
		}
		isAsset := strings.HasPrefix(name, "assets/")
		isLogo := brand != nil && brand.Logo == name
		if !allowedAsset(name) || (!isAsset && !isLogo) {
			return fmt.Errorf("%s: unsupported theme file; place browser assets in assets/", name)
		}
		if isAsset && strings.EqualFold(path.Ext(name), ".css") {
			if err := validateAssetCSS(name, content, contents); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateAssetCSS(name string, content []byte, contents map[string][]byte) error {
	if !utf8.Valid(content) || strings.Contains(strings.ToLower(string(content)), "</style") {
		return fmt.Errorf("%s: CSS must be UTF-8 without </style escapes", name)
	}
	inspection := htmlkit.InspectCSS(content)
	if inspection.HasImport || inspection.HasFileURL || len(inspection.HiddenPaths) > 0 {
		return fmt.Errorf("%s: CSS imports, file URLs, and hidden paths are not allowed", name)
	}
	for _, reference := range inspection.URLs {
		parsed, err := url.Parse(reference)
		if err != nil || parsed.Scheme != "" || parsed.Host != "" || strings.HasPrefix(reference, "/") || strings.ContainsAny(reference, "\\\x00\t\r\n") {
			return fmt.Errorf("%s: CSS URL %q must be a relative asset or fragment", name, reference)
		}
		if parsed.Path == "" && parsed.Fragment != "" {
			continue
		}
		if parsed.Path == "" || strings.ContainsAny(parsed.Path, "\\:\x00") || strings.HasPrefix(parsed.Path, "/") {
			return fmt.Errorf("%s: invalid CSS asset URL %q", name, reference)
		}
		for _, segment := range strings.Split(parsed.Path, "/") {
			if strings.HasPrefix(segment, ".") && segment != "." && segment != ".." {
				return fmt.Errorf("%s: CSS URL %q references a hidden path", name, reference)
			}
		}
		resolved := path.Join(path.Dir(name), parsed.Path)
		if !strings.HasPrefix(resolved, "assets/") {
			return fmt.Errorf("%s: CSS URL %q escapes assets/", name, reference)
		}
		if _, exists := contents[resolved]; !exists {
			return fmt.Errorf("%s: CSS asset %q does not exist", name, resolved)
		}
	}
	return nil
}
