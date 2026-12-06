package bundler

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

func packageName(path string) string {
	parts := strings.Split(path, "/")
	if strings.HasPrefix(path, "@") && len(parts) > 1 {
		return strings.Join(parts[:2], "/")
	}
	return parts[0]
}

func (p *projectFiles) packageDir(dir, name string) (string, error) {
	name = packageName(name)
	for {
		path := filepath.Join(dir, "node_modules", name)
		rel, err := p.relative(path)
		if err != nil {
			return "", err
		}
		if info, err := p.root.Stat(rel); err == nil {
			if info.IsDir() {
				return path, nil
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if dir == p.path {
			return "", nil
		}
		dir = filepath.Dir(dir)
	}
}

func (p *projectFiles) preparePath(path string) (bool, error) {
	if err := p.contained(path); err != nil {
		return false, err
	}
	for _, suffix := range []string{"", ".tsx", ".ts", ".jsx", ".js", ".mjs", ".json", ".css"} {
		rel, err := p.relative(path + suffix)
		if err != nil {
			return false, err
		}
		if info, err := p.root.Stat(rel); err == nil {
			metadataPath := path + suffix
			if info.IsDir() {
				metadataPath = filepath.Join(metadataPath, "_")
			}
			if err = p.metadata(metadataPath); err != nil {
				return false, err
			}
			return true, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

func (p *projectFiles) prepareResolve(dir, specifier string, config *projectConfig) (bool, error) {
	if strings.HasPrefix(specifier, "data:") || strings.HasPrefix(specifier, "#") {
		return true, nil
	}
	if strings.Contains(specifier, "://") {
		return false, fmt.Errorf("external import is not self-contained: %s", specifier)
	}
	if filepath.IsAbs(specifier) || strings.HasPrefix(specifier, ".") {
		return p.preparePath(configPath(dir, specifier, p.path))
	}
	available := false
	for key, values := range config.paths {
		match := specifier == key
		substitution := ""
		if before, after, wildcard := strings.Cut(key, "*"); wildcard && strings.HasPrefix(specifier, before) && strings.HasSuffix(specifier, after) && len(specifier) >= len(before)+len(after) {
			match = true
			substitution = specifier[len(before) : len(specifier)-len(after)]
		}
		if match {
			for _, target := range values {
				ok, err := p.preparePath(strings.Replace(target, "*", substitution, 1))
				if err != nil {
					return false, err
				}
				available = available || ok
			}
		}
	}
	if config.baseURL != "" {
		ok, err := p.preparePath(filepath.Join(config.baseURL, specifier))
		if err != nil {
			return false, err
		}
		available = available || ok
	}
	pkg, err := p.packageDir(dir, specifier)
	if err != nil {
		return false, err
	}
	if pkg != "" {
		if err = p.metadata(filepath.Join(pkg, "_")); err != nil {
			return false, err
		}
		return true, nil
	}
	return available, nil
}
