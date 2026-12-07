package bundler

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
)

func isValidPackageSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." {
		return false
	}
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if c <= ' ' || c == '\\' || c == '?' || c == '#' || c == '"' || c == '\'' || c == '<' || c == '>' {
			return false
		}
	}
	return true
}

func isValidBarePackageName(name string) bool {
	if name == "" || name[0] == '.' || name[0] == '_' {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

func isValidBarePackageSpecifier(specifier string) bool {
	if specifier == "" || strings.HasPrefix(specifier, ".") || strings.HasPrefix(specifier, "/") || strings.HasSuffix(specifier, "/") {
		return false
	}
	if strings.Contains(specifier, "://") || strings.ContainsAny(specifier, " \t\r\n\\?#\"'<>") {
		return false
	}
	parts := strings.Split(specifier, "/")
	startSub := 1
	if strings.HasPrefix(parts[0], "@") {
		if len(parts) < 2 || !isValidBarePackageName(parts[0][1:]) || !isValidBarePackageName(parts[1]) {
			return false
		}
		startSub = 2
	} else if !isValidBarePackageName(parts[0]) {
		return false
	}
	for _, seg := range parts[startSub:] {
		if !isValidPackageSegment(seg) {
			return false
		}
	}
	return true
}

func sanitizePackageVersion(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	for _, prefix := range []string{"workspace:", "file:", "link:", "portal:", "patch:", "git+", "http://", "https://", "npm:"} {
		if strings.HasPrefix(v, prefix) {
			return ""
		}
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		ok := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			c == '.' || c == '-' || c == '_' || c == '+' || c == '^' || c == '~'
		if !ok {
			return ""
		}
	}
	return v
}

func (p *projectFiles) packageVersions() map[string]string {
	data, err := p.read(filepath.Join(p.path, "package.json"))
	if err != nil {
		return nil
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil
	}
	versions := map[string]string{}
	for name, raw := range pkg.DevDependencies {
		if v := sanitizePackageVersion(raw); v != "" {
			versions[name] = v
		}
	}
	for name, raw := range pkg.Dependencies {
		if v := sanitizePackageVersion(raw); v != "" {
			versions[name] = v
		}
	}
	return versions
}

func splitPackageSpecifier(specifier string) (string, string) {
	pkg := packageName(specifier)
	subpath := strings.TrimPrefix(specifier, pkg)
	subpath = strings.TrimPrefix(subpath, "/")
	return pkg, subpath
}

func buildImportMap(externals []string, pkgVersions map[string]string) map[string]string {
	if len(externals) == 0 {
		return nil
	}
	base := ESMCDNBaseURL()
	reactVer := DefaultReactVersion
	if v := pkgVersions["react"]; v != "" {
		reactVer = v
	}
	reactDOMVer := reactVer
	if v := pkgVersions["react-dom"]; v != "" {
		reactDOMVer = v
	}

	imports := map[string]string{}
	needsReactBase := false
	needsReactDOMBase := false

	sorted := append([]string(nil), externals...)
	sort.Strings(sorted)

	for _, spec := range sorted {
		pkg, subpath := splitPackageSpecifier(spec)
		switch pkg {
		case "react":
			needsReactBase = true
			if subpath == "" {
				imports[spec] = base + "/react@" + reactVer
			} else {
				imports[spec] = base + "/react@" + reactVer + "/" + subpath + "?external=react"
			}
		case "react-dom":
			needsReactBase = true
			needsReactDOMBase = true
			if subpath == "" {
				imports[spec] = base + "/react-dom@" + reactDOMVer + "?external=react"
			} else {
				imports[spec] = base + "/react-dom@" + reactDOMVer + "/" + subpath + "?external=react"
			}
		default:
			needsReactBase = true
			needsReactDOMBase = true
			target := base + "/" + pkg
			if ver := pkgVersions[pkg]; ver != "" {
				target += "@" + ver
			}
			if subpath != "" {
				target += "/" + subpath
			}
			imports[spec] = target + "?external=react,react-dom"
		}
	}

	if needsReactBase {
		if _, exists := imports["react"]; !exists {
			imports["react"] = base + "/react@" + reactVer
		}
	}
	if needsReactDOMBase {
		if _, exists := imports["react-dom"]; !exists {
			imports["react-dom"] = base + "/react-dom@" + reactDOMVer + "?external=react"
		}
	}

	return imports
}

func marshalImportMap(imports map[string]string) string {
	if len(imports) == 0 {
		return ""
	}
	payload, err := json.Marshal(struct {
		Imports map[string]string `json:"imports"`
	}{Imports: imports})
	if err != nil {
		return ""
	}
	return closingScript.ReplaceAllString(string(payload), `<\/script`)
}
