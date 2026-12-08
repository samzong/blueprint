package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samzong/blueprint/internal/workspace"
	"golang.org/x/text/language"
)

type archiveConfig struct {
	Title        string
	Lang         string
	SourceURL    string
	DownloadName string
	Theme        string
}

type archivePayload struct {
	Title        string            `json:"title"`
	Lang         string            `json:"lang"`
	SourceURL    string            `json:"sourceUrl,omitempty"`
	DownloadName string            `json:"downloadName"`
	Documents    []ArchiveDocument `json:"documents"`
	Labels       Labels            `json:"labels"`
}

func loadArchiveSource(projectRoot string) (archiveConfig, []ArchiveDocument, []string, error) {
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return archiveConfig{}, nil, nil, err
	}
	defer root.Close()

	configRel := "src/docs.json"
	configBytes, err := workspace.ReadRegularFile(root, configRel, 1024*1024)
	if errors.Is(err, fs.ErrNotExist) {
		configRel = "src/archive.json"
		configBytes, err = workspace.ReadRegularFile(root, configRel, 1024*1024)
	}
	if err != nil {
		return archiveConfig{}, nil, nil, fmt.Errorf("%s: %w", configRel, err)
	}
	cfg, err := parseArchiveConfig(configBytes, configRel, projectRoot)
	if err != nil {
		return archiveConfig{}, nil, nil, err
	}

	docPaths, err := collectMarkdownFiles(projectRoot)
	if err != nil {
		return archiveConfig{}, nil, nil, err
	}
	if len(docPaths) == 0 {
		return archiveConfig{}, nil, nil, fmt.Errorf("%s: no Markdown documents found", filepath.Join(projectRoot, "src", "docs"))
	}

	known := make(map[string]struct{}, len(docPaths))
	for _, dp := range docPaths {
		known[dp] = struct{}{}
	}

	rawContents := make(map[string]string, len(docPaths))
	sourceFiles := make([]string, 0, len(docPaths)+2)
	sourceFiles = append(sourceFiles, configRel)

	for _, dp := range docPaths {
		rel := "src/docs/" + dp
		raw, err := readArchiveDocBytes(projectRoot, dp)
		if err != nil {
			return archiveConfig{}, nil, nil, err
		}
		if !utf8.Valid(raw) {
			return archiveConfig{}, nil, nil, fmt.Errorf("%s: document must be valid UTF-8", rel)
		}
		rawContents[dp] = string(raw)
		sourceFiles = append(sourceFiles, rel)
	}

	docs := make([]ArchiveDocument, 0, len(docPaths))
	for _, dp := range docPaths {
		doc, err := compileMarkdownDocument(dp, rawContents[dp], known)
		if err != nil {
			return archiveConfig{}, nil, nil, err
		}
		docs = append(docs, doc)
	}

	sortDocuments(docs)

	if _, err := root.Lstat("src/style.css"); err == nil {
		sourceFiles = append(sourceFiles, "src/style.css")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return archiveConfig{}, nil, nil, err
	}

	return cfg, docs, sourceFiles, nil
}

func parseArchiveConfig(raw []byte, filename string, projectRoot string) (archiveConfig, error) {
	if !utf8.Valid(raw) || len(bytes.TrimSpace(raw)) == 0 || bytes.TrimSpace(raw)[0] != '{' {
		return archiveConfig{}, fmt.Errorf("%s: expected a JSON object", filename)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return archiveConfig{}, fmt.Errorf("%s: expected a JSON object: %w", filename, err)
	}

	title, err := requiredJSONString(fields, "title", filename)
	if err != nil {
		return archiveConfig{}, err
	}

	lang := "en"
	if rawLang, exists := fields["lang"]; exists {
		var s string
		if err := json.Unmarshal(rawLang, &s); err != nil || strings.TrimSpace(s) == "" {
			return archiveConfig{}, fmt.Errorf("%s: lang must be a valid language tag", filename)
		}
		if _, err := language.Parse(s); err != nil {
			return archiveConfig{}, fmt.Errorf("%s: lang must be a valid language tag", filename)
		}
		lang = s
	}

	sourceURL := ""
	if rawURL, exists := fields["sourceUrl"]; exists {
		var s string
		if err := json.Unmarshal(rawURL, &s); err != nil {
			return archiveConfig{}, fmt.Errorf("%s: sourceUrl must be an http(s) URL", filename)
		}
		if strings.ContainsAny(s, " \t\r\n") {
			return archiveConfig{}, fmt.Errorf("%s: sourceUrl must be an http(s) URL", filename)
		}
		parsed, err := url.Parse(s)
		if err != nil {
			return archiveConfig{}, fmt.Errorf("%s: sourceUrl must be an http(s) URL", filename)
		}
		scheme := strings.ToLower(parsed.Scheme)
		if (scheme != "http" && scheme != "https") || parsed.Host == "" {
			return archiveConfig{}, fmt.Errorf("%s: sourceUrl must be an http(s) URL", filename)
		}
		if !strings.HasSuffix(s, "/") {
			s += "/"
		}
		sourceURL = s
	}

	downloadName := filepath.Base(projectRoot) + ".zip"
	if rawDownload, exists := fields["downloadName"]; exists {
		var s string
		if err := json.Unmarshal(rawDownload, &s); err != nil {
			return archiveConfig{}, fmt.Errorf("%s: downloadName must be a filename", filename)
		}
		if strings.TrimSpace(s) == "" || strings.ContainsAny(s, "/\\\x00") || s == "." || s == ".." {
			return archiveConfig{}, fmt.Errorf("%s: downloadName must be a filename", filename)
		}
		downloadName = s
	}

	theme := ""
	if rawTheme, exists := fields["theme"]; exists {
		var s string
		if err := json.Unmarshal(rawTheme, &s); err != nil || strings.TrimSpace(s) == "" {
			return archiveConfig{}, fmt.Errorf("%s: theme must be a non-empty string", filename)
		}
		theme = strings.TrimSpace(s)
	}

	return archiveConfig{
		Title:        title,
		Lang:         lang,
		SourceURL:    sourceURL,
		DownloadName: downloadName,
		Theme:        theme,
	}, nil
}

func requiredJSONString(fields map[string]json.RawMessage, field string, filename string) (string, error) {
	raw, exists := fields[field]
	if !exists {
		return "", fmt.Errorf("%s: %s must be a non-empty string", filename, field)
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s: %s must be a non-empty string", filename, field)
	}
	return value, nil
}

func collectMarkdownFiles(projectRoot string) ([]string, error) {
	rootReal, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return nil, err
	}
	docsDir := filepath.Join(projectRoot, "src", "docs")
	info, err := os.Lstat(docsDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		return nil, fmt.Errorf("%s: expected docs directory", docsDir)
	}

	visited := make(map[string]struct{})
	var files []string

	validateTarget := func(targetPath string, resolved string) error {
		if !isInsideDir(rootReal, resolved) {
			return fmt.Errorf("%s: symbolic link points outside the project directory", targetPath)
		}
		rel, err := filepath.Rel(rootReal, resolved)
		if err != nil {
			return err
		}
		for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
			if seg == "." || seg == "" {
				continue
			}
			if strings.HasPrefix(seg, ".") || seg == "node_modules" {
				return fmt.Errorf("%s: symbolic link points to a hidden or excluded path", targetPath)
			}
		}
		return nil
	}

	var walk func(current string, prefix string) error
	walk = func(current string, prefix string) error {
		canonical, err := filepath.EvalSymlinks(current)
		if err != nil {
			return err
		}
		if err := validateTarget(current, canonical); err != nil {
			return err
		}
		statInfo, err := os.Stat(canonical)
		if err != nil {
			return err
		}
		if !statInfo.IsDir() {
			return fmt.Errorf("%s: expected a directory", current)
		}
		if _, seen := visited[canonical]; seen {
			return nil
		}
		visited[canonical] = struct{}{}

		entries, err := os.ReadDir(current)
		if err != nil {
			return err
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})

		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			relPath := name
			if prefix != "" {
				relPath = prefix + "/" + name
			}
			fullPath := filepath.Join(current, name)
			linfo, err := os.Lstat(fullPath)
			if err != nil {
				return err
			}
			isDir := linfo.IsDir()
			isRegular := linfo.Mode().IsRegular()
			if linfo.Mode()&os.ModeSymlink != 0 {
				resolved, err := filepath.EvalSymlinks(fullPath)
				if err != nil {
					return err
				}
				if err := validateTarget(fullPath, resolved); err != nil {
					return err
				}
				tinfo, err := os.Stat(resolved)
				if err != nil {
					return err
				}
				isDir = tinfo.IsDir()
				isRegular = tinfo.Mode().IsRegular()
			}
			if isDir {
				if err := walk(fullPath, relPath); err != nil {
					return err
				}
			} else if isRegular && strings.HasSuffix(name, ".md") {
				files = append(files, relPath)
			}
		}
		return nil
	}

	if err := walk(docsDir, ""); err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func readArchiveDocBytes(projectRoot string, relDocPath string) ([]byte, error) {
	rootReal, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return nil, err
	}
	full := filepath.Join(projectRoot, "src", "docs", filepath.FromSlash(relDocPath))
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return nil, err
	}
	if !isInsideDir(rootReal, resolved) {
		return nil, fmt.Errorf("%s: path escapes project root", relDocPath)
	}
	return os.ReadFile(resolved)
}

func sortDocuments(docs []ArchiveDocument) {
	sort.Slice(docs, func(i, j int) bool {
		return compareArchivePaths(docs[i].Path, docs[j].Path)
	})
}

func compareArchivePaths(left, right string) bool {
	if left == right {
		return false
	}
	leftParts := strings.Split(left, "/")
	rightParts := strings.Split(right, "/")
	limit := len(leftParts)
	if len(rightParts) < limit {
		limit = len(rightParts)
	}
	for i := 0; i < limit; i++ {
		ls, rs := leftParts[i], rightParts[i]
		leftReadme := i == len(leftParts)-1 && ls == "README.md"
		rightReadme := i == len(rightParts)-1 && rs == "README.md"
		if leftReadme != rightReadme {
			return leftReadme
		}
		if ls != rs {
			return naturalLess(ls, rs)
		}
	}
	return len(leftParts) < len(rightParts)
}

func naturalLess(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ca, cb := a[ia], b[ib]
		da := ca >= '0' && ca <= '9'
		db := cb >= '0' && cb <= '9'
		if da && db {
			ja := ia
			for ja < len(a) && a[ja] >= '0' && a[ja] <= '9' {
				ja++
			}
			jb := ib
			for jb < len(b) && b[jb] >= '0' && b[jb] <= '9' {
				jb++
			}
			na, errA := strconv.ParseUint(a[ia:ja], 10, 64)
			nb, errB := strconv.ParseUint(b[ib:jb], 10, 64)
			if errA == nil && errB == nil && na != nb {
				return na < nb
			}
			if ja-ia != jb-ib {
				return (ja - ia) < (jb - ib)
			}
			ia, ib = ja, jb
			continue
		}
		if ca != cb {
			return ca < cb
		}
		ia++
		ib++
	}
	return len(a) < len(b)
}

func buildAgentDocuments(cfg archiveConfig, docs []ArchiveDocument) (string, string) {
	header := []string{fmt.Sprintf("> %d documents", len(docs))}
	if cfg.SourceURL != "" {
		header = append(header, fmt.Sprintf("> Source: %s", cfg.SourceURL))
	}

	docURL := func(docPath string) string {
		if cfg.SourceURL == "" {
			return ""
		}
		parts := strings.Split(docPath, "/")
		for i, part := range parts {
			parts[i] = url.PathEscape(part)
		}
		return cfg.SourceURL + strings.Join(parts, "/")
	}

	var indexLines []string
	indexLines = append(indexLines, "# "+cfg.Title, "")
	indexLines = append(indexLines, header...)
	indexLines = append(indexLines, "", "## Documents", "")
	for _, doc := range docs {
		u := docURL(doc.Path)
		line := fmt.Sprintf("- `%s` — %s", doc.Path, doc.Title)
		if u != "" {
			line += " — " + u
		}
		indexLines = append(indexLines, line)
	}
	indexLines = append(indexLines, "")

	var fullLines []string
	fullLines = append(fullLines, "# "+cfg.Title, "")
	fullLines = append(fullLines, header...)
	fullLines = append(fullLines, "")
	for _, doc := range docs {
		u := docURL(doc.Path)
		about := []string{"path: " + doc.Path}
		if u != "" {
			about = append(about, "source: "+u)
		}
		section := fmt.Sprintf("=== %s · %s ===\n%s\n\n%s\n", doc.Path, doc.Title, strings.Join(about, "\n"), strings.TrimRight(doc.Content, " \t\r\n"))
		fullLines = append(fullLines, section)
	}

	return strings.Join(indexLines, "\n"), strings.Join(fullLines, "\n")
}

func isInsideDir(baseDir, candidate string) bool {
	rel, err := filepath.Rel(baseDir, candidate)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}
