package delivery

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

const MaxAssetsIgnoreBytes = 256 * 1024

func LoadAssetsIgnoreFile(dir string) (*AssetsIgnore, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(".assetsignore")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf(".assetsignore: symlinks and non-regular files are not allowed")
	}
	if info.Size() > MaxAssetsIgnoreBytes {
		return nil, fmt.Errorf(".assetsignore: exceeds %d bytes", MaxAssetsIgnoreBytes)
	}
	f, err := root.Open(".assetsignore")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, MaxAssetsIgnoreBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > MaxAssetsIgnoreBytes {
		return nil, fmt.Errorf(".assetsignore: exceeds %d bytes", MaxAssetsIgnoreBytes)
	}
	return ParseAssetsIgnore(raw), nil
}

type ignoreRule struct {
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
	hasSlash bool
}

type AssetsIgnore struct {
	rules []ignoreRule
}

func ParseAssetsIgnore(raw []byte) *AssetsIgnore {
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	rules := make([]ignoreRule, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		rule := ignoreRule{}
		if strings.HasPrefix(trimmed, "!") {
			rule.negated = true
			trimmed = strings.TrimPrefix(trimmed, "!")
		}
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "/") {
			rule.anchored = true
			trimmed = strings.TrimPrefix(trimmed, "/")
		}
		if strings.HasSuffix(trimmed, "/") {
			rule.dirOnly = true
			trimmed = strings.TrimSuffix(trimmed, "/")
		}
		if trimmed == "" {
			continue
		}
		rule.hasSlash = strings.Contains(trimmed, "/")
		rule.pattern = trimmed
		rules = append(rules, rule)
	}
	return &AssetsIgnore{rules: rules}
}

func (a *AssetsIgnore) Match(relSlash string, isDir bool) bool {
	if a == nil || len(a.rules) == 0 {
		return false
	}
	rel := strings.TrimPrefix(path.Clean(relSlash), "/")
	if rel == "" || rel == "." {
		return false
	}
	ignored := false
	for _, rule := range a.rules {
		if rule.dirOnly && !isDir {
			if matchRulePrefix(rule, rel) {
				ignored = !rule.negated
			}
			continue
		}
		if matchRule(rule, rel) {
			ignored = !rule.negated
		}
	}
	return ignored
}

func matchRulePrefix(rule ignoreRule, rel string) bool {
	parts := strings.Split(rel, "/")
	for i := 1; i < len(parts); i++ {
		if matchRule(rule, strings.Join(parts[:i], "/")) {
			return true
		}
	}
	return false
}

func matchRule(rule ignoreRule, rel string) bool {
	if rule.anchored || rule.hasSlash {
		return matchGlob(rule.pattern, rel)
	}
	parts := strings.Split(rel, "/")
	for _, segment := range parts {
		if matchGlob(rule.pattern, segment) {
			return true
		}
	}
	return false
}

func matchGlob(pattern, name string) bool {
	if !strings.Contains(pattern, "**") {
		matched, err := path.Match(pattern, name)
		return err == nil && matched
	}
	return matchDoublestar(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchDoublestar(patParts, nameParts []string) bool {
	if len(patParts) == 0 {
		return len(nameParts) == 0
	}
	if patParts[0] == "**" {
		if matchDoublestar(patParts[1:], nameParts) {
			return true
		}
		if len(nameParts) > 0 {
			return matchDoublestar(patParts, nameParts[1:])
		}
		return false
	}
	if len(nameParts) == 0 {
		return false
	}
	matched, err := path.Match(patParts[0], nameParts[0])
	if err != nil || !matched {
		return false
	}
	return matchDoublestar(patParts[1:], nameParts[1:])
}
