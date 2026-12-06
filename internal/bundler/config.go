package bundler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

type projectConfig struct {
	options map[string]any
	baseURL string
	paths   map[string][]string
}

func decodeConfig(data []byte, value any) error {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	out := append([]byte(nil), data...)
	quoted, escaped := false, false
	for i := 0; i < len(out); i++ {
		if quoted {
			if escaped {
				escaped = false
			} else if out[i] == '\\' {
				escaped = true
			} else if out[i] == '"' {
				quoted = false
			}
			continue
		}
		if out[i] == '"' {
			quoted = true
		} else if out[i] == '/' && i+1 < len(out) {
			if out[i+1] == '/' {
				for i < len(out) && out[i] != '\n' {
					out[i] = ' '
					i++
				}
			} else if out[i+1] == '*' {
				out[i], out[i+1] = ' ', ' '
				i += 2
				for ; i+1 < len(out) && !(out[i] == '*' && out[i+1] == '/'); i++ {
					out[i] = ' '
				}
				if i+1 >= len(out) {
					return fmt.Errorf("unterminated configuration comment")
				}
				out[i], out[i+1] = ' ', ' '
				i++
			}
		}
	}
	quoted, escaped = false, false
	for i, c := range out {
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
		} else if c == '"' {
			quoted = true
		} else if c == ',' {
			j := i + 1
			for j < len(out) && strings.ContainsRune(" \t\r\n", rune(out[j])) {
				j++
			}
			if j < len(out) && (out[j] == '}' || out[j] == ']') {
				out[i] = ' '
			}
		}
	}
	return json.Unmarshal(out, value)
}

func (p *projectFiles) contained(path string) error {
	for {
		rel, err := p.relative(path)
		if err != nil {
			return err
		}
		if _, err = p.root.Stat(rel); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		path = filepath.Dir(path)
	}
}

func (p *projectFiles) config() (*projectConfig, string, error) {
	config := &projectConfig{options: map[string]any{}}
	for _, name := range []string{"tsconfig.json", "jsconfig.json"} {
		path := filepath.Join(p.path, name)
		if _, err := p.read(path); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, "", err
		}
		if err := p.loadConfig(path, config, map[string]bool{}); err != nil {
			return nil, "", err
		}
		break
	}
	data, err := json.Marshal(map[string]any{"compilerOptions": config.options})
	return config, string(data), err
}

func (p *projectFiles) loadConfig(path string, config *projectConfig, visiting map[string]bool) error {
	if visiting[path] {
		return fmt.Errorf("configuration inheritance cycle: %s", path)
	}
	visiting[path] = true
	defer delete(visiting, path)
	data, err := p.read(path)
	if err != nil {
		return err
	}
	var raw struct {
		Extends json.RawMessage `json:"extends"`
		Options map[string]any  `json:"compilerOptions"`
	}
	if err = decodeConfig(data, &raw); err != nil {
		return fmt.Errorf("invalid configuration %s: %w", path, err)
	}
	var bases []string
	if len(raw.Extends) > 0 {
		var base string
		if json.Unmarshal(raw.Extends, &base) == nil {
			bases = []string{base}
		} else if err = json.Unmarshal(raw.Extends, &bases); err != nil {
			return fmt.Errorf("invalid configuration inheritance: %s", path)
		}
	}
	for _, base := range bases {
		resolved, err := p.configBase(filepath.Dir(path), base)
		if err != nil {
			return err
		}
		inherited := &projectConfig{options: map[string]any{}}
		if err = p.loadConfig(resolved, inherited, visiting); err != nil {
			return err
		}
		for key, value := range inherited.options {
			config.options[key] = value
		}
		if inherited.baseURL != "" {
			config.baseURL = inherited.baseURL
		}
		if inherited.paths != nil {
			config.paths = inherited.paths
		}
	}
	if base, ok := raw.Options["baseUrl"].(string); ok {
		config.baseURL = configPath(filepath.Dir(path), base, p.path)
		if err = p.contained(config.baseURL); err != nil {
			return err
		}
		raw.Options["baseUrl"] = config.baseURL
	}
	if value, ok := raw.Options["paths"]; ok {
		data, _ := json.Marshal(value)
		paths := map[string][]string{}
		if err = json.Unmarshal(data, &paths); err != nil {
			return fmt.Errorf("invalid configuration paths: %s", path)
		}
		base := config.baseURL
		if base == "" {
			base = filepath.Dir(path)
		}
		for key, values := range paths {
			for i, value := range values {
				values[i] = configPath(base, value, p.path)
				if err = p.contained(strings.Split(values[i], "*")[0]); err != nil {
					return err
				}
			}
			paths[key] = values
		}
		config.paths = paths
		raw.Options["paths"] = paths
	}
	for key, value := range raw.Options {
		config.options[key] = value
	}
	return nil
}

func configPath(dir, path, root string) string {
	path = strings.ReplaceAll(path, "${configDir}", root)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	return filepath.Clean(path)
}

func (p *projectFiles) configBase(dir, base string) (string, error) {
	if filepath.IsAbs(base) || strings.HasPrefix(base, ".") {
		if base == "." || base == ".." {
			base = filepath.Join(base, "tsconfig.json")
		}
		base = configPath(dir, base, p.path)
	} else {
		pkg, err := p.packageDir(dir, base)
		if err != nil || pkg == "" {
			return "", fmt.Errorf("configuration package is unavailable inside ProjectRoot: %s", base)
		}
		name := packageName(base)
		base = filepath.Join(pkg, strings.TrimPrefix(strings.TrimPrefix(base, name), "/"))
		if data, err := p.read(filepath.Join(pkg, "package.json")); err == nil {
			var metadata struct {
				TSConfig string `json:"tsconfig"`
			}
			if err = json.Unmarshal(data, &metadata); err != nil {
				return "", err
			}
			if metadata.TSConfig != "" {
				base = configPath(pkg, metadata.TSConfig, p.path)
			}
		}
		if rel, err := p.relative(base); err == nil {
			if info, err := p.root.Stat(rel); err == nil && info.IsDir() {
				base = filepath.Join(base, "tsconfig.json")
			}
		}
	}
	for _, candidate := range []string{base, base + ".json"} {
		if _, err := p.read(candidate); err == nil {
			return candidate, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("configuration is unavailable inside ProjectRoot: %s", base)
}
