package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
)

type ListOptions struct {
	Deployed bool
	Workers  int
}

type ProjectSummary struct {
	Path        string  `json:"path"`
	Name        string  `json:"name,omitempty"`
	Kind        string  `json:"kind,omitempty"`
	ProjectID   string  `json:"projectId,omitempty"`
	Entry       string  `json:"entry,omitempty"`
	CreatedWith string  `json:"createdWith,omitempty"`
	Deployed    bool    `json:"deployed"`
	URL         *string `json:"url"`
	Protected   *bool   `json:"protected,omitempty"`
	Theme       *string `json:"theme"`
	CustomStyle bool    `json:"customStyle,omitempty"`
	UpdatedAt   *string `json:"updatedAt"`
	Error       string  `json:"error,omitempty"`
}

var htmlThemeAttrPattern = regexp.MustCompile(`(?i)<html\b[^>]*\bdata-blueprint-theme\s*=\s*(?:"([^"]+)"|'([^']+)')`)

func detectProjectTheme(root *os.Root, entry string) string {
	for _, rel := range []string{"src/slides.json", "src/docs.json", "src/archive.json"} {
		data, err := ReadRegularFile(root, rel, 64*1024)
		if err != nil {
			continue
		}
		var cfg struct {
			Theme string `json:"theme"`
		}
		if json.Unmarshal(data, &cfg) == nil {
			if value := strings.TrimSpace(cfg.Theme); value != "" {
				return value
			}
		}
	}
	cleanEntry := filepath.FromSlash(entry)
	if cleanEntry == "" || !filepath.IsLocal(cleanEntry) {
		return ""
	}
	info, err := root.Lstat(cleanEntry)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	file, err := root.Open(cleanEntry)
	if err != nil {
		return ""
	}
	defer file.Close()
	head, err := io.ReadAll(io.LimitReader(file, 4096))
	if err != nil {
		return ""
	}
	if match := htmlThemeAttrPattern.FindSubmatch(head); len(match) >= 3 {
		value := bytes.TrimSpace(match[1])
		if len(value) == 0 {
			value = bytes.TrimSpace(match[2])
		}
		if len(value) > 0 {
			return string(value)
		}
	}
	return ""
}

func hasCustomStyle(root *os.Root) bool {
	for _, rel := range []string{"src/style.css", "src/index.css"} {
		info, err := root.Lstat(rel)
		if err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func (project ProjectSummary) MarshalJSON() ([]byte, error) {
	if project.Error != "" {
		return json.Marshal(struct {
			Path     string  `json:"path"`
			Deployed bool    `json:"deployed"`
			URL      *string `json:"url"`
			Error    string  `json:"error"`
		}{Path: project.Path, Error: project.Error})
	}
	type summary ProjectSummary
	return json.Marshal(summary(project))
}

func isPrunedDirName(name string) bool {
	switch name {
	case ".git", ".cache", ".Trash", "Library", "node_modules", ".blueprint",
		".build", "vendor", "target", ".venv", "venv", "__pycache__",
		".next", ".nuxt", ".turbo", ".svelte-kit", ".output",
		"Pods", "DerivedData", ".gradle", ".idea", ".tox",
		".pytest_cache", ".mypy_cache", ".ruff_cache", "dist-newstyle",
		".cargo", ".rustup", ".npm", ".pnpm-store", ".bun", ".yarn",
		".gem", ".m2", ".ivy2", ".pub-cache", ".nuget",
		".pyenv", ".rbenv", ".nvm", ".fnm", ".asdf", ".volta", ".conda",
		".docker", ".colima", ".orbstack", ".kube", ".helm", ".terraform.d",
		".homebrew", ".vscode", ".cursor", ".gemini", ".codex", ".claude",
		".copilot", ".grok", ".codeium", ".gnupg", ".ssh",
		"Applications", "Movies", "Music", "Pictures", "Parallels":
		return true
	}
	return false
}

func isHomeXDGSystemDir(homeDir, fullPath string) bool {
	if homeDir == "" {
		return false
	}
	localRoot := filepath.Join(homeDir, ".local")
	if !pathWithinRoot(localRoot, fullPath) || fullPath == localRoot {
		return false
	}
	rel, err := filepath.Rel(localRoot, fullPath)
	if err != nil {
		return false
	}
	first := strings.Split(filepath.ToSlash(rel), "/")[0]
	switch first {
	case "share", "state", "bin", "lib", "include":
		return true
	}
	return false
}

func readProjectSummary(root *os.Root, fullPath string) ProjectSummary {
	summary := ProjectSummary{Path: fullPath}
	manifest, readErr := readManifest(root)
	if readErr != nil {
		summary.Error = readErr.Error()
		return summary
	}
	summary.Name, summary.Kind, summary.ProjectID = manifest.Name, string(manifest.Kind), manifest.ProjectID
	summary.Entry, summary.CreatedWith = manifest.Entry, manifest.CreatedWith
	protected := false
	if deployment := manifest.Deployment; deployment != nil {
		summary.Deployed = true
		summary.URL = &deployment.URL
		protected = deployment.Credentials != nil || (deployment.Protected != nil && *deployment.Protected)
	}
	summary.Protected = &protected
	if manifest.Theme != nil {
		summary.Theme = &manifest.Theme.ID
	} else if detected := detectProjectTheme(root, manifest.Entry); detected != "" {
		summary.Theme = &detected
	}
	summary.CustomStyle = hasCustomStyle(root)
	for _, candidate := range []string{filepath.FromSlash(manifest.Entry), ManifestFilename} {
		info, statErr := root.Stat(candidate)
		if statErr == nil {
			updated := info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z")
			summary.UpdatedAt = &updated
			break
		}
	}
	return summary
}

func ListProjects(ctx context.Context, root string, opts ListOptions) ([]ProjectSummary, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	boundary, err := OpenSafeRoot(abs)
	if err != nil {
		return nil, err
	}
	defer boundary.Close()

	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	workers = max(1, min(workers, 16))

	homeDir, _ := os.UserHomeDir()
	if homeDir != "" {
		homeDir = filepath.Clean(homeDir)
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	projects := []ProjectSummary{}
	discoveredPaths := []string{}
	sem := make(chan struct{}, workers)

	var walk func(current *os.Root, fullPath string, depth int, ownRoot bool)
	walk = func(current *os.Root, fullPath string, depth int, ownRoot bool) {
		if ownRoot {
			defer current.Close()
		}
		if ctx.Err() != nil {
			return
		}
		dirFile, openErr := current.Open(".")
		if openErr != nil {
			return
		}
		entries, readErr := dirFile.ReadDir(-1)
		dirFile.Close()
		if readErr != nil {
			return
		}

		var subdirs []string
		for _, entry := range entries {
			mode := entry.Type()
			if mode&os.ModeSymlink != 0 {
				continue
			}
			name := entry.Name()
			if mode.IsDir() {
				if isPrunedDirName(name) || isHomeXDGSystemDir(homeDir, filepath.Join(fullPath, name)) {
					continue
				}
				subdirs = append(subdirs, name)
				continue
			}
			if name == ManifestFilename && mode.IsRegular() {
				summary := readProjectSummary(current, fullPath)
				mu.Lock()
				discoveredPaths = append(discoveredPaths, fullPath)
				if !opts.Deployed || summary.Deployed {
					projects = append(projects, summary)
				}
				mu.Unlock()
			}
		}

		for _, name := range subdirs {
			if ctx.Err() != nil {
				return
			}
			childRoot, childErr := current.OpenRoot(name)
			if childErr != nil {
				continue
			}
			childPath := filepath.Join(fullPath, name)
			select {
			case sem <- struct{}{}:
				wg.Add(1)
				go func(cr *os.Root, cp string, d int) {
					defer wg.Done()
					defer func() { <-sem }()
					walk(cr, cp, d, true)
				}(childRoot, childPath, depth+1)
				continue
			default:
			}
			walk(childRoot, childPath, depth+1, true)
		}
	}

	walk(boundary, abs, 0, false)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Path < projects[j].Path })
	if !opts.Deployed {
		replaceIndexedRoot(abs, discoveredPaths)
	}
	return projects, nil
}
