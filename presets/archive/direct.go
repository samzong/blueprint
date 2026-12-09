package archive

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/samzong/blueprint"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/workspace"
)

func HasMarkdownFiles(dir string) bool {
	paths, err := collectDirectMarkdown(dir)
	return err == nil && len(paths) > 0
}

func StageMarkdown(ctx context.Context, targetPath, dst string) (catalog.SiteOutput, error) {
	if err := checkContext(ctx); err != nil {
		return catalog.SiteOutput{}, err
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	info, err := os.Lstat(absTarget)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return catalog.SiteOutput{}, fmt.Errorf("markdown target must not be a symbolic link")
	}
	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return catalog.SiteOutput{}, err
	}

	var rootDir string
	var docPaths []string
	var title string
	if info.IsDir() {
		rootDir = absTarget
		title = filepath.Base(absTarget)
		docPaths, err = collectDirectMarkdown(absTarget)
		if err != nil {
			return catalog.SiteOutput{}, err
		}
		if len(docPaths) == 0 {
			return catalog.SiteOutput{}, fmt.Errorf("%s: no Markdown documents found", absTarget)
		}
	} else {
		rootDir = filepath.Dir(absTarget)
		name := filepath.Base(absTarget)
		title = strings.TrimSuffix(name, filepath.Ext(name))
		docPaths = []string{name}
	}

	root, err := workspace.OpenSafeRoot(rootDir)
	if err != nil {
		return catalog.SiteOutput{}, err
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
			return catalog.SiteOutput{}, err
		}
		if !utf8.Valid(raw) {
			return catalog.SiteOutput{}, fmt.Errorf("%s: document must be valid UTF-8", dp)
		}
		doc, err := compileMarkdownDocument(dp, string(raw), known)
		if err != nil {
			return catalog.SiteOutput{}, err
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
		return catalog.SiteOutput{}, fmt.Errorf("load archive runtime: %w", err)
	}
	runtimeJS := strings.TrimSpace(string(runtimeJSBytes))
	if closingScriptPattern.MatchString(runtimeJS) {
		return catalog.SiteOutput{}, fmt.Errorf("docs runtime contains </script")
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
		return catalog.SiteOutput{}, err
	}

	styleBlock := "<style>\n" + strings.TrimSpace(archiveBaseCSS) + "\n</style>"
	scriptBlock := "<script>\nconst ARCHIVE = " + payloadJSON + ";\n" + runtimeJS + "\n</script>"

	rendered := renderArchiveHTML(templateData{
		Title:       cfg.Title,
		Lang:        cfg.Lang,
		SourceHash:  "direct",
		Labels:      labels,
		StyleBlock:  styleBlock,
		InitialHTML: docs[0].HTML,
		ScriptBlock: scriptBlock,
	})
	llmsIndex, llmsFull := buildAgentDocuments(cfg, docs)
	withOutputs := htmlkit.InjectOutputsMeta(rendered, map[string]string{
		"llms.txt":      sha256Hex([]byte(llmsIndex)),
		"llms-full.txt": sha256Hex([]byte(llmsFull)),
	})
	stampedHTML := htmlkit.InjectBuildStamp(withOutputs, string(catalog.KindDocs), "direct")

	if err := os.MkdirAll(dstAbs, 0755); err != nil {
		return catalog.SiteOutput{}, err
	}
	dstRoot, err := workspace.OpenSafeRoot(dstAbs)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	defer dstRoot.Close()

	if err := workspace.AtomicWrite(dstRoot, "index.html", stampedHTML, 0644); err != nil {
		return catalog.SiteOutput{}, err
	}
	if err := workspace.AtomicWrite(dstRoot, "llms.txt", []byte(llmsIndex), 0644); err != nil {
		return catalog.SiteOutput{}, err
	}
	if err := workspace.AtomicWrite(dstRoot, "llms-full.txt", []byte(llmsFull), 0644); err != nil {
		return catalog.SiteOutput{}, err
	}

	return catalog.SiteOutput{
		RootDir:    dstAbs,
		EntryFile:  filepath.Join(dstAbs, "index.html"),
		SingleFile: false,
	}, nil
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
