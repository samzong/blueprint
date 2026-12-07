package archive

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/samzong/blueprint"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/version"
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

type Preset struct{}

func New() *Preset {
	return &Preset{}
}

func init() {
	catalog.Register(New())
}

func (p *Preset) Spec() catalog.PresetSpec {
	return catalog.PresetSpec{
		ID:                 catalog.PresetArchive,
		Delivery:           catalog.KindStaticDir,
		SupportsUserTheme:  true,
		SupportsOutputFlag: true,
		CompiledSources:    []string{"src/archive.json", "src/docs"},
		Summary:            "Searchable, downloadable Markdown archive with llms.txt index",
	}
}

func (p *Preset) Create(ctx catalog.BuildContext) (string, error) {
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

	plan, activeThemeID, themeCSS, err := resolveCreateTheme(projectRoot, ctx, cfg)
	if err != nil {
		return "", err
	}
	if closingStylePattern.MatchString(themeCSS) {
		return "", fmt.Errorf("theme CSS contains </style")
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

	built, err := buildArchive(projectRoot, cfg, docs, hashFiles, customCSS, runtimeJS, activeThemeID, themeCSS)
	if err != nil {
		return "", err
	}

	if err := writeArchiveBundle(entryFile, built); err != nil {
		return "", err
	}

	if isInsideDir(projectRoot, entryFile) {
		createdWith := ctx.Version
		if strings.TrimSpace(createdWith) == "" {
			createdWith = version.Version
		}
		var opts []workspace.RecordOptions
		if plan.ThemeRecord != nil {
			opts = append(opts, workspace.RecordOptions{Theme: plan.ThemeRecord})
		} else if plan.RemoveSnapshot {
			opts = append(opts, workspace.RecordOptions{ClearTheme: true})
		}
		if _, err := workspace.RecordProject(projectRoot, catalog.PresetArchive, entryFile, createdWith, opts...); err != nil {
			return "", err
		}
	}

	return entryFile, nil
}

func (p *Preset) StageSite(ctx catalog.BuildContext, dst string) (catalog.SiteOutput, error) {
	if err := checkContext(ctx.Context); err != nil {
		return catalog.SiteOutput{}, err
	}
	projectRoot, err := filepath.Abs(ctx.ProjectRoot)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return catalog.SiteOutput{}, err
	}

	cfg, docs, sourceFiles, customCSS, runtimeJS, err := loadAndValidateInputs(projectRoot)
	if err != nil {
		return catalog.SiteOutput{}, err
	}

	activeThemeID, themeCSS, err := resolveStageTheme(projectRoot, ctx, cfg)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	if closingStylePattern.MatchString(themeCSS) {
		return catalog.SiteOutput{}, fmt.Errorf("theme CSS contains </style")
	}

	hashFiles := append([]string(nil), sourceFiles...)
	if !ctx.NoTheme {
		themeFiles, err := collectThemeSnapshotFiles(projectRoot)
		if err != nil {
			return catalog.SiteOutput{}, err
		}
		hashFiles = append(hashFiles, themeFiles...)
	}

	built, err := buildArchive(projectRoot, cfg, docs, hashFiles, customCSS, runtimeJS, activeThemeID, themeCSS)
	if err != nil {
		return catalog.SiteOutput{}, err
	}

	entryFile := filepath.Join(dstAbs, "index.html")
	if err := validateWriteTargets(projectRoot, sourceFiles, entryFile); err != nil {
		return catalog.SiteOutput{}, err
	}
	if err := writeArchiveBundle(entryFile, built); err != nil {
		return catalog.SiteOutput{}, err
	}

	return catalog.SiteOutput{
		RootDir:    dstAbs,
		EntryFile:  entryFile,
		SingleFile: false,
	}, nil
}

func (p *Preset) Check(ctx catalog.CheckContext) error {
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
			return fmt.Errorf("archive check requires HTML or EntryPath")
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
			if len(bytes.TrimSpace(data)) == 0 {
				return fmt.Errorf("%s: %s must not be empty", entryName, companion)
			}
		}
	}

	if ctx.ProjectRoot != "" {
		projectRoot, err := filepath.Abs(ctx.ProjectRoot)
		if err != nil {
			return err
		}
		manifest, err := workspace.ReadCompatibleManifest(projectRoot, catalog.PresetArchive)
		if err != nil {
			return err
		}
		var themeRef *workspace.ThemeRef
		if manifest != nil {
			themeRef = manifest.Theme
		}
		if err := themes.VerifySnapshot(projectRoot, themeRef); err != nil {
			return err
		}
		_, _, sourceFiles, err := loadArchiveSource(projectRoot)
		if err != nil {
			return err
		}
		themeFiles, err := collectThemeSnapshotFiles(projectRoot)
		if err != nil {
			return err
		}
		sourceFiles = append(sourceFiles, themeFiles...)
		sourceHash, err := htmlkit.ComputeSourceHash(projectRoot, sourceFiles)
		if err != nil {
			return err
		}
		if !htmlkit.VerifyFastCheck(htmlBytes, string(catalog.PresetArchive), sourceHash) {
			return fmt.Errorf("%s: stale or tampered archive build stamp; rebuild with blueprint create archive", entryName)
		}
	}

	return nil
}

type builtArchive struct {
	html     []byte
	llmsTxt  []byte
	llmsFull []byte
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
		return archiveConfig{}, nil, nil, "", "", fmt.Errorf("load archive runtime: %w", err)
	}
	runtimeJS := strings.TrimSpace(string(runtimeJSBytes))
	if closingScriptPattern.MatchString(runtimeJS) {
		return archiveConfig{}, nil, nil, "", "", fmt.Errorf("archive runtime contains </script")
	}

	return cfg, docs, sourceFiles, customCSS, runtimeJS, nil
}

func buildArchive(projectRoot string, cfg archiveConfig, docs []ArchiveDocument, hashFiles []string, customCSS string, runtimeJS string, themeID string, themeCSS string) (builtArchive, error) {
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

	var buf bytes.Buffer
	err = archivePage(templateData{
		Title:       cfg.Title,
		Lang:        cfg.Lang,
		SourceHash:  sourceHash,
		SourceURL:   cfg.SourceURL,
		ThemeID:     themeID,
		Labels:      labels,
		StyleBlock:  styleBlock,
		InitialHTML: docs[0].HTML,
		ScriptBlock: scriptBlock,
	}).Render(context.Background(), &buf)
	if err != nil {
		return builtArchive{}, fmt.Errorf("render archive HTML: %w", err)
	}

	stampedHTML := htmlkit.InjectBuildStamp(buf.Bytes(), string(catalog.PresetArchive), sourceHash)
	llmsIndex, llmsFull := buildAgentDocuments(cfg, docs)

	return builtArchive{
		html:     stampedHTML,
		llmsTxt:  []byte(llmsIndex),
		llmsFull: []byte(llmsFull),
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

func isInsideDir(root string, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func checkContext(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}
