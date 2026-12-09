package markdown

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	stdhtml "html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samzong/blueprint"
	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/workspace"
)

//go:embed archive.css
var archiveBaseCSS string

var closingScriptPattern = regexp.MustCompile(`(?i)</script`)

type archiveConfig struct {
	Title        string
	Lang         string
	DownloadName string
}

type archivePayload struct {
	Title        string            `json:"title"`
	Lang         string            `json:"lang"`
	DownloadName string            `json:"downloadName"`
	Documents    []ArchiveDocument `json:"documents"`
	Labels       Labels            `json:"labels"`
}

type templateData struct {
	Title       string
	Lang        string
	Labels      Labels
	StyleBlock  string
	InitialHTML string
	ScriptBlock string
}

func HasMarkdownFiles(dir string) bool {
	paths, err := collectDirectMarkdown(dir)
	return err == nil && len(paths) > 0
}

func StageMarkdown(ctx context.Context, targetPath, dst string) (delivery.SiteOutput, error) {
	if err := checkContext(ctx); err != nil {
		return delivery.SiteOutput{}, err
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return delivery.SiteOutput{}, err
	}
	info, err := os.Lstat(absTarget)
	if err != nil {
		return delivery.SiteOutput{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return delivery.SiteOutput{}, fmt.Errorf("markdown target must not be a symbolic link")
	}
	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return delivery.SiteOutput{}, err
	}

	var rootDir string
	var docPaths []string
	var title string
	if info.IsDir() {
		rootDir = absTarget
		title = filepath.Base(absTarget)
		docPaths, err = collectDirectMarkdown(absTarget)
		if err != nil {
			return delivery.SiteOutput{}, err
		}
		if len(docPaths) == 0 {
			return delivery.SiteOutput{}, fmt.Errorf("%s: no Markdown documents found", absTarget)
		}
	} else {
		rootDir = filepath.Dir(absTarget)
		name := filepath.Base(absTarget)
		title = strings.TrimSuffix(name, filepath.Ext(name))
		docPaths = []string{name}
	}

	root, err := workspace.OpenSafeRoot(rootDir)
	if err != nil {
		return delivery.SiteOutput{}, err
	}
	defer root.Close()

	known := make(map[string]struct{}, len(docPaths))
	for _, dp := range docPaths {
		known[dp] = struct{}{}
	}

	docs := make([]ArchiveDocument, 0, len(docPaths))
	for _, dp := range docPaths {
		raw, err := workspace.ReadRegularFile(root, dp, 4*1024*1024)
		if err != nil {
			return delivery.SiteOutput{}, err
		}
		if !utf8.Valid(raw) {
			return delivery.SiteOutput{}, fmt.Errorf("%s: document must be valid UTF-8", dp)
		}
		doc, err := compileMarkdownDocument(dp, string(raw), known)
		if err != nil {
			return delivery.SiteOutput{}, err
		}
		docs = append(docs, doc)
	}
	sortDocuments(docs)

	if len(docs) == 1 && strings.TrimSpace(docs[0].Title) != "" {
		title = docs[0].Title
	}
	if strings.TrimSpace(title) == "" {
		title = "Documents"
	}
	cfg := archiveConfig{
		Title:        title,
		Lang:         "en",
		DownloadName: "documents.md",
	}

	runtimeJSBytes, err := blueprint.EmbeddedAssetsFS.ReadFile("assets/runtime/archive-runtime.js")
	if err != nil {
		return delivery.SiteOutput{}, fmt.Errorf("load markdown runtime: %w", err)
	}
	runtimeJS := strings.TrimSpace(string(runtimeJSBytes))
	if closingScriptPattern.MatchString(runtimeJS) {
		return delivery.SiteOutput{}, fmt.Errorf("markdown runtime contains </script")
	}
	labels := labelsForLang(cfg.Lang, len(docs))
	payload := archivePayload{
		Title:        cfg.Title,
		Lang:         cfg.Lang,
		DownloadName: cfg.DownloadName,
		Documents:    docs,
		Labels:       labels,
	}
	payloadJSON, err := encodeScriptJSON(payload)
	if err != nil {
		return delivery.SiteOutput{}, err
	}

	styleBlock := "<style>\n" + strings.TrimSpace(archiveBaseCSS) + "\n</style>"
	scriptBlock := "<script>\nconst ARCHIVE = " + payloadJSON + ";\n" + runtimeJS + "\n</script>"

	rendered := renderArchiveHTML(templateData{
		Title:       cfg.Title,
		Lang:        cfg.Lang,
		Labels:      labels,
		StyleBlock:  styleBlock,
		InitialHTML: docs[0].HTML,
		ScriptBlock: scriptBlock,
	})
	llmsIndex, llmsFull := buildAgentDocuments(cfg, docs)

	if err := os.MkdirAll(dstAbs, 0o755); err != nil {
		return delivery.SiteOutput{}, err
	}
	dstRoot, err := workspace.OpenSafeRoot(dstAbs)
	if err != nil {
		return delivery.SiteOutput{}, err
	}
	defer dstRoot.Close()

	if err := workspace.AtomicWrite(dstRoot, "index.html", rendered, 0o644); err != nil {
		return delivery.SiteOutput{}, err
	}
	if err := workspace.AtomicWrite(dstRoot, "llms.txt", []byte(llmsIndex), 0o644); err != nil {
		return delivery.SiteOutput{}, err
	}
	if err := workspace.AtomicWrite(dstRoot, "llms-full.txt", []byte(llmsFull), 0o644); err != nil {
		return delivery.SiteOutput{}, err
	}

	return delivery.SiteOutput{
		RootDir:    dstAbs,
		EntryFile:  filepath.Join(dstAbs, "index.html"),
		SingleFile: false,
	}, nil
}

func renderArchiveHTML(data templateData) []byte {
	var b bytes.Buffer
	b.WriteString("<!doctype html>\n<html lang=\"")
	b.WriteString(stdhtml.EscapeString(data.Lang))
	b.WriteString("\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<link rel=\"icon\" href=\"data:,\">\n<title>")
	b.WriteString(stdhtml.EscapeString(data.Title))
	b.WriteString("</title>\n<link rel=\"alternate\" type=\"text/markdown\" title=\"LLMs Summary\" href=\"./llms.txt\">\n<link rel=\"alternate\" type=\"text/markdown\" title=\"LLMs Full\" href=\"./llms-full.txt\">\n")
	b.WriteString(data.StyleBlock)
	b.WriteString("\n</head>\n<body>\n<div class=\"shell\">\n<aside>\n<header class=\"brand\">\n<h1>")
	b.WriteString(stdhtml.EscapeString(data.Title))
	b.WriteString("</h1>\n<p id=\"doc-count\"></p>\n</header>\n<div class=\"filter\">\n<button class=\"download-button\" id=\"download\" type=\"button\">")
	b.WriteString(stdhtml.EscapeString(data.Labels.Download))
	b.WriteString("</button>\n<input id=\"filter\" type=\"search\" aria-label=\"")
	b.WriteString(stdhtml.EscapeString(data.Labels.Search))
	b.WriteString("\" placeholder=\"")
	b.WriteString(stdhtml.EscapeString(data.Labels.Search))
	b.WriteString("\" autocomplete=\"off\">\n</div>\n<details class=\"agent\" id=\"agent\" open>\n<summary class=\"agent-title\">Agent</summary>\n<div class=\"agent-controls\">\n<button class=\"agent-button\" id=\"copy-doc\" type=\"button\">")
	b.WriteString(stdhtml.EscapeString(data.Labels.CopyDoc))
	b.WriteString("</button>\n<button class=\"agent-button\" id=\"copy-agent-url\" type=\"button\">")
	b.WriteString(stdhtml.EscapeString(data.Labels.CopyAgentURL))
	b.WriteString("</button>\n<p class=\"agent-links\"><a id=\"llms-index\" href=\"llms.txt\">llms.txt</a><a id=\"llms-full\" href=\"llms-full.txt\">llms-full.txt</a></p>\n</div>\n</details>\n<nav id=\"docs\"></nav>\n</aside>\n<main>\n<article>\n<p class=\"meta\" id=\"meta\"></p>\n<div class=\"content\" id=\"content\">")
	b.WriteString(data.InitialHTML)
	b.WriteString("</div>\n</article>\n</main>\n</div>\n")
	b.WriteString(data.ScriptBlock)
	b.WriteString("\n</body>\n</html>\n")
	return b.Bytes()
}

func encodeScriptJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	s := string(data)
	s = strings.ReplaceAll(s, "\u2028", `\u2028`)
	s = strings.ReplaceAll(s, "\u2029", `\u2029`)
	return s, nil
}

func collectDirectMarkdown(dir string) ([]string, error) {
	var docs []string
	var walk func(current, prefix string) error
	walk = func(current, prefix string) error {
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
			full := filepath.Join(current, name)
			info, err := os.Lstat(full)
			if err != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			rel := name
			if prefix != "" {
				rel = prefix + "/" + name
			}
			if info.IsDir() {
				if err := walk(full, rel); err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(name))
			if ext == ".md" || ext == ".markdown" {
				docs = append(docs, rel)
			}
		}
		return nil
	}
	if err := walk(dir, ""); err != nil {
		return nil, err
	}
	return docs, nil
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

	var indexLines []string
	indexLines = append(indexLines, "# "+cfg.Title, "")
	indexLines = append(indexLines, header...)
	indexLines = append(indexLines, "", "## Documents", "")
	for _, doc := range docs {
		indexLines = append(indexLines, fmt.Sprintf("- `%s` — %s", doc.Path, doc.Title))
	}
	indexLines = append(indexLines, "")

	var fullLines []string
	fullLines = append(fullLines, "# "+cfg.Title, "")
	fullLines = append(fullLines, header...)
	fullLines = append(fullLines, "")
	for _, doc := range docs {
		section := fmt.Sprintf("=== %s · %s ===\npath: %s\n\n%s\n", doc.Path, doc.Title, doc.Path, strings.TrimRight(doc.Content, " \t\r\n"))
		fullLines = append(fullLines, section)
	}

	return strings.Join(indexLines, "\n"), strings.Join(fullLines, "\n")
}

func checkContext(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}
