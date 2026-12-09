package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/samzong/blueprint"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/llmskit"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
	"golang.org/x/net/html"
)

//go:embed archive.css
var archiveBaseCSS string

var requiredIDs = []string{
	"docs",
	"content",
	"meta",
	"filter",
	"download",
	"doc-count",
	"agent",
	"copy-doc",
	"copy-agent-url",
	"llms-index",
	"llms-full",
}

var closingStylePattern = regexp.MustCompile(`(?i)</style`)
var closingScriptPattern = regexp.MustCompile(`(?i)</script`)

type Handler struct{}

func New() *Handler {
	return &Handler{}
}

func init() {
	catalog.Register(New())
}

func (h *Handler) Spec() catalog.KindSpec {
	return catalog.KindSpec{
		ID:         catalog.KindDocs,
		Compilable: true,
		Summary:    "Searchable Markdown documentation site with llms.txt index",
	}
}

func (h *Handler) Init(ctx catalog.BuildContext) (catalog.InitResult, error) {
	if err := checkContext(ctx.Context); err != nil {
		return catalog.InitResult{}, err
	}
	root, err := workspace.OpenSafeRoot(ctx.ProjectRoot)
	if err != nil {
		return catalog.InitResult{}, err
	}
	defer root.Close()
	for _, cfgName := range []string{"src/docs.json", "src/archive.json"} {
		if _, err := root.Lstat(cfgName); err == nil {
			return catalog.InitResult{
				EntryPath: filepath.Join(ctx.ProjectRoot, "index.html"),
				Adopted:   true,
			}, nil
		} else if !os.IsNotExist(err) {
			return catalog.InitResult{}, err
		}
	}
	if err := root.MkdirAll(filepath.Join("src", "docs"), 0755); err != nil {
		return catalog.InitResult{}, err
	}
	srcRoot, err := workspace.OpenDirectory(root, "src")
	if err != nil {
		return catalog.InitResult{}, err
	}
	defer srcRoot.Close()
	docsRoot, err := workspace.OpenDirectory(srcRoot, "docs")
	if err != nil {
		return catalog.InitResult{}, err
	}
	defer docsRoot.Close()
	title := filepath.Base(ctx.ProjectRoot)
	if title == "" || title == "." {
		title = "Documentation"
	}
	starterConfig, _ := json.MarshalIndent(map[string]any{
		"title":        title,
		"lang":         "en",
		"downloadName": title + ".zip",
	}, "", "  ")
	if err := writeIfAbsent(srcRoot, "docs.json", append(starterConfig, '\n')); err != nil {
		return catalog.InitResult{}, err
	}
	starterDoc := "# " + title + "\n\nAdd Markdown files under `src/docs/` and run `blueprint build`.\n"
	if err := writeIfAbsent(docsRoot, "index.md", []byte(starterDoc)); err != nil {
		return catalog.InitResult{}, err
	}
	return catalog.InitResult{
		EntryPath: filepath.Join(ctx.ProjectRoot, "index.html"),
		Scaffold:  true,
	}, nil
}

func writeIfAbsent(dir *os.Root, name string, data []byte) error {
	f, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		if os.IsExist(err) {
			return nil
		}
		return err
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func (h *Handler) Build(ctx catalog.BuildContext) (string, error) {
	if err := checkContext(ctx.Context); err != nil {
		return "", err
	}
	projectRoot, err := filepath.Abs(ctx.ProjectRoot)
	if err != nil {
		return "", err
	}

	cfg, docs, sourceFiles, customCSS, runtimeJS, err := loadAndValidateInputs(projectRoot)
	if err != nil {
		return "", err
	}

	plan, activeThemeID, themeCSS, themeJS, err := resolveBuildTheme(projectRoot, ctx, cfg)
	if err != nil {
		return "", err
	}
	if closingStylePattern.MatchString(themeCSS) {
		return "", fmt.Errorf("theme CSS contains </style")
	}
	if closingScriptPattern.MatchString(themeJS) {
		return "", fmt.Errorf("theme script contains </script")
	}

	entryFile := filepath.Join(projectRoot, "index.html")
	if strings.TrimSpace(ctx.OutputPath) != "" {
		entryFile, err = filepath.Abs(ctx.OutputPath)
		if err != nil {
			return "", err
		}
	}

	if err := validateWriteTargets(projectRoot, sourceFiles, entryFile); err != nil {
		return "", err
	}

	if plan.RemoveSnapshot {
		if err := themes.RemoveSnapshot(projectRoot); err != nil {
			return "", err
		}
	}
	if plan.ValidatedTheme != nil {
		if _, err := themes.ApplySnapshot(projectRoot, plan.ValidatedTheme); err != nil {
			return "", err
		}
	}

	themeFiles, err := collectThemeSnapshotFiles(projectRoot)
	if err != nil {
		return "", err
	}
	hashFiles := append(append([]string(nil), sourceFiles...), themeFiles...)

	built, err := buildArchive(projectRoot, cfg, docs, hashFiles, customCSS, runtimeJS, activeThemeID, themeCSS, themeJS)
	if err != nil {
		return "", err
	}

	if err := writeArchiveBundle(entryFile, built); err != nil {
		return "", err
	}

	return entryFile, nil
}

func (h *Handler) SourceHash(projectRoot string) (string, error) {
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", err
	}
	_, _, sourceFiles, err := loadArchiveSource(absRoot)
	if err != nil {
		return "", err
	}
	themeFiles, err := collectThemeSnapshotFiles(absRoot)
	if err != nil {
		return "", err
	}
	sourceFiles = append(sourceFiles, themeFiles...)
	return htmlkit.ComputeSourceHash(absRoot, sourceFiles)
}

func (h *Handler) Check(ctx catalog.CheckContext) error {
	if err := checkContext(ctx.Context); err != nil {
		return err
	}

	entryName := ctx.EntryPath
	if entryName == "" {
		entryName = "index.html"
	}

	htmlBytes := ctx.HTML
	if len(htmlBytes) == 0 {
		if ctx.EntryPath == "" {
			return fmt.Errorf("docs check requires HTML or EntryPath")
		}
		data, err := readTargetFile(ctx.EntryPath)
		if err != nil {
			return err
		}
		htmlBytes = data
	}

	if err := htmlkit.CheckDocumentBasics(entryName, htmlBytes); err != nil {
		return err
	}
	if _, err := htmlkit.CheckExternalHTML(entryName, htmlBytes, true); err != nil {
		return err
	}
	if err := verifyArchiveDOMAndPayload(entryName, htmlBytes); err != nil {
		return err
	}

	if ctx.EntryPath != "" {
		entryDir := filepath.Dir(ctx.EntryPath)
		for _, companion := range []string{"llms.txt", "llms-full.txt"} {
			companionPath := filepath.Join(entryDir, companion)
			data, err := readTargetFile(companionPath)
			if err != nil {
				return fmt.Errorf("%s: missing or unreadable %s: %w", entryName, companion, err)
			}
			if err := llmskit.ValidateCompanion(companion, data); err != nil {
				return fmt.Errorf("%s: %w", entryName, err)
			}
		}
	}

	if ctx.ProjectRoot != "" {
		projectRoot, err := filepath.Abs(ctx.ProjectRoot)
		if err != nil {
			return err
		}
		manifest, err := workspace.ReadManifest(projectRoot)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if manifest != nil {
			if err := themes.VerifySnapshot(projectRoot, manifest.Theme); err != nil {
				return err
			}
		}
		sourceHash, err := h.SourceHash(projectRoot)
		if err != nil {
			return err
		}
		stamp := htmlkit.InspectBuildStamp(htmlBytes)
		if !stamp.Present || !stamp.Intact || !catalog.MatchesStampKind(stamp.Preset, catalog.KindDocs) || stamp.SourceHash != sourceHash {
			return fmt.Errorf("%s: stale or tampered docs build stamp; rebuild with blueprint build", entryName)
		}
	}

	return nil
}

type builtArchive struct {
	html     []byte
	llmsTxt  []byte
	llmsFull []byte
}

type templateData struct {
	Title       string
	Lang        string
	SourceHash  string
	SourceURL   string
	ThemeID     string
	Labels      Labels
	StyleBlock  string
	InitialHTML string
	ScriptBlock string
}

func renderArchiveHTML(data templateData) []byte {
	var b bytes.Buffer
	b.WriteString("<!doctype html>\n<html lang=\"")
	b.WriteString(stdhtml.EscapeString(data.Lang))
	b.WriteString("\" data-blueprint-kind=\"docs\" data-blueprint-source-sha256=\"")
	b.WriteString(stdhtml.EscapeString(data.SourceHash))
	b.WriteString("\"")
	if data.ThemeID != "" {
		b.WriteString(" data-blueprint-theme=\"")
		b.WriteString(stdhtml.EscapeString(data.ThemeID))
		b.WriteString("\"")
	}
	b.WriteString(">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<link rel=\"icon\" href=\"data:,\">\n<title>")
	b.WriteString(stdhtml.EscapeString(data.Title))
	b.WriteString("</title>\n<link rel=\"alternate\" type=\"text/markdown\" title=\"LLMs Summary\" href=\"./llms.txt\">\n<link rel=\"alternate\" type=\"text/markdown\" title=\"LLMs Full\" href=\"./llms-full.txt\">\n")
	b.WriteString(data.StyleBlock)
	b.WriteString("\n</head>\n<body>\n<div class=\"shell\">\n<aside>\n<header class=\"brand\">\n<h1>")
	b.WriteString(stdhtml.EscapeString(data.Title))
	b.WriteString("</h1>\n<p id=\"doc-count\"></p>\n")
	if data.SourceURL != "" {
		b.WriteString("<p class=\"brand-source\"><a href=\"")
		b.WriteString(stdhtml.EscapeString(data.SourceURL))
		b.WriteString("\" target=\"_blank\" rel=\"noreferrer\">")
		b.WriteString(stdhtml.EscapeString(data.Labels.Source))
		b.WriteString(" ↗</a></p>\n")
	}
	b.WriteString("</header>\n<div class=\"filter\">\n<button class=\"download-button\" id=\"download\" type=\"button\">")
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

func loadAndValidateInputs(projectRoot string) (archiveConfig, []ArchiveDocument, []string, string, string, error) {
	cfg, docs, sourceFiles, err := loadArchiveSource(projectRoot)
	if err != nil {
		return archiveConfig{}, nil, nil, "", "", err
	}

	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return archiveConfig{}, nil, nil, "", "", err
	}
	defer root.Close()

	var customCSS string
	customBytes, err := workspace.ReadRegularFile(root, "src/style.css", 2*1024*1024)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return archiveConfig{}, nil, nil, "", "", fmt.Errorf("src/style.css: %w", err)
	}
	if err == nil {
		if !utf8.Valid(customBytes) {
			return archiveConfig{}, nil, nil, "", "", fmt.Errorf("src/style.css: expected valid UTF-8")
		}
		if closingStylePattern.Match(customBytes) {
			return archiveConfig{}, nil, nil, "", "", fmt.Errorf("src/style.css: contains </style")
		}
		ins := htmlkit.InspectCSS(customBytes)
		if ins.HasFileURL {
			return archiveConfig{}, nil, nil, "", "", fmt.Errorf("src/style.css: contains file:// URLs")
		}
		if len(ins.HiddenPaths) > 0 {
			return archiveConfig{}, nil, nil, "", "", fmt.Errorf("src/style.css: hidden path %q is excluded from deployment", ins.HiddenPaths[0])
		}
		customCSS = string(customBytes)
	}

	runtimeJSBytes, err := blueprint.EmbeddedAssetsFS.ReadFile("assets/runtime/archive-runtime.js")
	if err != nil {
		return archiveConfig{}, nil, nil, "", "", fmt.Errorf("load docs runtime: %w", err)
	}
	runtimeJS := strings.TrimSpace(string(runtimeJSBytes))
	if closingScriptPattern.MatchString(runtimeJS) {
		return archiveConfig{}, nil, nil, "", "", fmt.Errorf("docs runtime contains </script")
	}

	return cfg, docs, sourceFiles, customCSS, runtimeJS, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func buildArchive(projectRoot string, cfg archiveConfig, docs []ArchiveDocument, hashFiles []string, customCSS string, runtimeJS string, themeID string, themeCSS string, themeJS string) (builtArchive, error) {
	sourceHash, err := htmlkit.ComputeSourceHash(projectRoot, hashFiles)
	if err != nil {
		return builtArchive{}, err
	}

	labels := labelsForLang(cfg.Lang, len(docs))
	payload := archivePayload{
		Title:        cfg.Title,
		Lang:         cfg.Lang,
		SourceURL:    cfg.SourceURL,
		DownloadName: cfg.DownloadName,
		Documents:    docs,
		Labels:       labels,
	}
	payloadJSON, err := encodeScriptJSON(payload)
	if err != nil {
		return builtArchive{}, err
	}

	var styleParts []string
	styleParts = append(styleParts, strings.TrimSpace(archiveBaseCSS))
	if strings.TrimSpace(themeCSS) != "" {
		styleParts = append(styleParts, strings.TrimSpace(themeCSS))
	}
	if strings.TrimSpace(customCSS) != "" {
		styleParts = append(styleParts, strings.TrimSpace(customCSS))
	}
	styleBlock := "<style>\n" + strings.Join(styleParts, "\n") + "\n</style>"
	scriptBlock := "<script>\nconst ARCHIVE = " + payloadJSON + ";\n" + runtimeJS + "\n</script>"
	if strings.TrimSpace(themeJS) != "" {
		scriptBlock += "\n<script>\n" + strings.TrimSpace(themeJS) + "\n</script>"
	}

	llmsIndex, llmsFull := buildAgentDocuments(cfg, docs)
	llmsTxtBytes := []byte(llmsIndex)
	llmsFullBytes := []byte(llmsFull)

	rendered := renderArchiveHTML(templateData{
		Title:       cfg.Title,
		Lang:        cfg.Lang,
		SourceHash:  sourceHash,
		SourceURL:   cfg.SourceURL,
		ThemeID:     themeID,
		Labels:      labels,
		StyleBlock:  styleBlock,
		InitialHTML: docs[0].HTML,
		ScriptBlock: scriptBlock,
	})
	withOutputs := htmlkit.InjectOutputsMeta(rendered, map[string]string{
		"llms.txt":      sha256Hex(llmsTxtBytes),
		"llms-full.txt": sha256Hex(llmsFullBytes),
	})
	stampedHTML := htmlkit.InjectBuildStamp(withOutputs, string(catalog.KindDocs), sourceHash)

	return builtArchive{
		html:     stampedHTML,
		llmsTxt:  llmsTxtBytes,
		llmsFull: llmsFullBytes,
	}, nil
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

func validateWriteTargets(projectRoot string, sourceFiles []string, entryFile string) error {
	outDir := filepath.Dir(entryFile)
	rootReal, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return err
	}
	targets := []string{
		entryFile,
		filepath.Join(outDir, "llms.txt"),
		filepath.Join(outDir, "llms-full.txt"),
	}
	for _, target := range targets {
		if info, lerr := os.Lstat(target); lerr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("output must not be a symbolic link: %s", target)
			}
			resolvedTarget, rerr := filepath.EvalSymlinks(target)
			if rerr != nil {
				return rerr
			}
			for _, src := range sourceFiles {
				srcResolved, serr := filepath.EvalSymlinks(filepath.Join(rootReal, filepath.FromSlash(src)))
				if serr == nil && resolvedTarget == srcResolved {
					return fmt.Errorf("output must not overwrite source file %s", src)
				}
			}
		} else if !errors.Is(lerr, fs.ErrNotExist) {
			return lerr
		}
	}
	return nil
}

func writeArchiveBundle(entryFile string, built builtArchive) error {
	outDir := filepath.Dir(entryFile)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}

	outRoot, err := workspace.OpenSafeRoot(outDir)
	if err != nil {
		return err
	}
	defer outRoot.Close()

	if err := workspace.AtomicWrite(outRoot, filepath.Base(entryFile), built.html, 0o644); err != nil {
		return err
	}
	if err := workspace.AtomicWrite(outRoot, "llms.txt", built.llmsTxt, 0o644); err != nil {
		return err
	}
	if err := workspace.AtomicWrite(outRoot, "llms-full.txt", built.llmsFull, 0o644); err != nil {
		return err
	}
	return nil
}

func verifyArchiveDOMAndPayload(filename string, htmlBytes []byte) error {
	doc, err := html.Parse(bytes.NewReader(htmlBytes))
	if err != nil {
		return fmt.Errorf("%s: invalid HTML: %w", filename, err)
	}

	foundIDs := make(map[string]bool, len(requiredIDs))
	var scripts []string

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			for _, attr := range n.Attr {
				if strings.EqualFold(attr.Key, "id") {
					foundIDs[attr.Val] = true
				}
			}
			if strings.EqualFold(n.Data, "script") && n.FirstChild != nil {
				var sb strings.Builder
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.TextNode {
						sb.WriteString(c.Data)
					}
				}
				scripts = append(scripts, sb.String())
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	for _, id := range requiredIDs {
		if !foundIDs[id] {
			return fmt.Errorf("%s: missing #%s", filename, id)
		}
	}

	payloadRaw := ""
	for _, script := range scripts {
		if idx := strings.Index(script, "const ARCHIVE = "); idx >= 0 {
			rest := script[idx+len("const ARCHIVE = "):]
			if end := strings.Index(rest, ";\n"); end >= 0 {
				payloadRaw = rest[:end]
			} else if end := strings.IndexByte(rest, ';'); end >= 0 {
				payloadRaw = rest[:end]
			} else {
				payloadRaw = strings.TrimSpace(rest)
			}
			break
		}
	}
	if payloadRaw == "" {
		return fmt.Errorf("%s: missing ARCHIVE payload", filename)
	}

	var decoded archivePayload
	if err := json.Unmarshal([]byte(payloadRaw), &decoded); err != nil {
		return fmt.Errorf("%s: invalid ARCHIVE payload: %w", filename, err)
	}
	if len(decoded.Documents) == 0 {
		return fmt.Errorf("%s: ARCHIVE documents must be a non-empty array", filename)
	}
	return nil
}

func readTargetFile(targetPath string) ([]byte, error) {
	dir := filepath.Dir(targetPath)
	root, err := workspace.OpenSafeRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.ReadRegularFile(root, filepath.Base(targetPath), 0)
}

func checkContext(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}
