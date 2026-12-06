package progress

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
	"time"
	"unicode/utf8"

	"github.com/samzong/blueprint"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/version"
	"github.com/samzong/blueprint/internal/workspace"
	"golang.org/x/net/html"
)

//go:embed progress.css
var progressBaseCSS string

var closingStylePattern = regexp.MustCompile(`(?i)</style`)

type Preset struct{}

func New() *Preset {
	return &Preset{}
}

func init() {
	catalog.Register(New())
}

func (p *Preset) Spec() catalog.PresetSpec {
	return catalog.PresetSpec{
		ID:                 catalog.PresetProgress,
		Delivery:           catalog.KindStaticSingle,
		SupportsUserTheme:  false,
		SupportsOutputFlag: true,
		CompiledSources:    []string{"src/progress.json"},
		Summary:            "Structured project status and decision tracker",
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

	if err := ensureStarterProgress(projectRoot); err != nil {
		return "", err
	}

	htmlBytes, sourceFiles, err := compileProgress(projectRoot)
	if err != nil {
		return "", err
	}

	entryFile := filepath.Join(projectRoot, "index.html")
	if strings.TrimSpace(ctx.OutputPath) != "" {
		entryFile, err = filepath.Abs(ctx.OutputPath)
		if err != nil {
			return "", err
		}
	}

	if err := htmlkit.CheckDocumentBasics(entryFile, htmlBytes); err != nil {
		return "", err
	}
	if _, err := htmlkit.CheckExternalHTML(entryFile, htmlBytes, false); err != nil {
		return "", err
	}

	if err := writeProgressOutput(projectRoot, sourceFiles, entryFile, htmlBytes); err != nil {
		return "", err
	}

	if isInsideDir(projectRoot, entryFile) {
		createdWith := ctx.Version
		if strings.TrimSpace(createdWith) == "" {
			createdWith = version.Version
		}
		if _, err := workspace.RecordProject(projectRoot, catalog.PresetProgress, entryFile, createdWith); err != nil {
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

	htmlBytes, sourceFiles, err := compileProgress(projectRoot)
	if err != nil {
		return catalog.SiteOutput{}, err
	}

	entryFile := filepath.Join(dstAbs, "index.html")
	if err := writeProgressOutput(projectRoot, sourceFiles, entryFile, htmlBytes); err != nil {
		return catalog.SiteOutput{}, err
	}

	return catalog.SiteOutput{
		RootDir:    dstAbs,
		EntryFile:  entryFile,
		SingleFile: true,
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
			return fmt.Errorf("progress check requires HTML or EntryPath")
		}
		data, err := readRegularHostFile(ctx.EntryPath)
		if err != nil {
			return err
		}
		htmlBytes = data
	}

	if err := htmlkit.CheckDocumentBasics(entryName, htmlBytes); err != nil {
		return err
	}
	if _, err := htmlkit.CheckExternalHTML(entryName, htmlBytes, false); err != nil {
		return err
	}
	if !hasProgressPresetAttr(htmlBytes) {
		return fmt.Errorf("%s: missing data-blueprint-preset=\"progress\"", entryName)
	}

	if ctx.ProjectRoot != "" {
		projectRoot, err := filepath.Abs(ctx.ProjectRoot)
		if err != nil {
			return err
		}
		_, sourceFiles, err := loadProgressSource(projectRoot)
		if err != nil {
			return err
		}
		sourceHash, err := htmlkit.ComputeSourceHash(projectRoot, sourceFiles)
		if err != nil {
			return err
		}
		if !htmlkit.VerifyFastCheck(htmlBytes, string(catalog.PresetProgress), sourceHash) {
			return fmt.Errorf("%s: stale or tampered progress build stamp; rebuild with blueprint create progress", entryName)
		}
	}

	return nil
}

func ensureStarterProgress(projectRoot string) error {
	sourcePath := filepath.Join(projectRoot, "src", "progress.json")
	if _, err := os.Lstat(sourcePath); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(projectRoot)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("output directory must be empty: %s", projectRoot)
	}

	srcDir := filepath.Join(projectRoot, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		return err
	}

	starter := map[string]any{
		"title":      "Project progress",
		"lang":       "en",
		"goal":       "Deliver the agreed outcome with verified evidence.",
		"updated_at": time.Now().UTC().Format(time.RFC3339),
		"status":     "on_track",
		"decisions":  []any{},
		"phases": []any{
			map[string]any{
				"id":    "delivery",
				"title": "Delivery",
				"items": []any{
					map[string]any{
						"id":     "confirm-outcome",
						"title":  "Confirm the outcome",
						"status": "active",
						"result": "Define acceptance evidence before implementation.",
						"links":  []any{},
					},
				},
			},
		},
	}
	data, err := json.MarshalIndent(starter, "", "  ")
	if err != nil {
		return err
	}

	srcRoot, err := workspace.OpenSafeRoot(srcDir)
	if err != nil {
		return err
	}
	defer srcRoot.Close()
	return workspace.AtomicWrite(srcRoot, "progress.json", append(data, '\n'), 0o644)
}

func loadProgressSource(projectRoot string) (progressConfig, []string, error) {
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return progressConfig{}, nil, err
	}
	defer root.Close()

	raw, err := workspace.ReadRegularFile(root, "src/progress.json", 4*1024*1024)
	if err != nil {
		return progressConfig{}, nil, fmt.Errorf("src/progress.json: %w", err)
	}
	cfg, err := parseProgress(raw, filepath.Join(projectRoot, "src", "progress.json"))
	if err != nil {
		return progressConfig{}, nil, err
	}

	sourceFiles := []string{"src/progress.json"}
	if _, lerr := root.Lstat("src/style.css"); lerr == nil {
		sourceFiles = append(sourceFiles, "src/style.css")
	} else if !errors.Is(lerr, fs.ErrNotExist) {
		return progressConfig{}, nil, lerr
	}

	return cfg, sourceFiles, nil
}

func compileProgress(projectRoot string) ([]byte, []string, error) {
	cfg, sourceFiles, err := loadProgressSource(projectRoot)
	if err != nil {
		return nil, nil, err
	}

	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()

	var customCSS string
	customBytes, err := workspace.ReadRegularFile(root, "src/style.css", 2*1024*1024)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("src/style.css: %w", err)
	}
	if err == nil {
		if !utf8.Valid(customBytes) {
			return nil, nil, fmt.Errorf("src/style.css: expected valid UTF-8")
		}
		if closingStylePattern.Match(customBytes) {
			return nil, nil, fmt.Errorf("src/style.css: contains </style")
		}
		ins := htmlkit.InspectCSS(customBytes)
		if ins.HasFileURL {
			return nil, nil, fmt.Errorf("src/style.css: contains file:// URLs")
		}
		if len(ins.HiddenPaths) > 0 {
			return nil, nil, fmt.Errorf("src/style.css: hidden path %q is excluded from deployment", ins.HiddenPaths[0])
		}
		customCSS = string(customBytes)
	}

	tokensBytes, err := blueprint.EmbeddedAssetsFS.ReadFile("assets/runtime/tokens.css")
	if err != nil {
		return nil, nil, fmt.Errorf("load tokens.css: %w", err)
	}
	styleParts := []string{
		strings.TrimSpace(string(tokensBytes)),
		strings.TrimSpace(progressBaseCSS),
	}
	if strings.TrimSpace(customCSS) != "" {
		styleParts = append(styleParts, strings.TrimSpace(customCSS))
	}
	styleBlock := "<style>\n" + strings.Join(styleParts, "\n") + "\n</style>"

	sourceHash, err := htmlkit.ComputeSourceHash(projectRoot, sourceFiles)
	if err != nil {
		return nil, nil, err
	}

	view := buildTemplateData(cfg, sourceHash, styleBlock)

	var buf bytes.Buffer
	if err := progressPage(view).Render(context.Background(), &buf); err != nil {
		return nil, nil, fmt.Errorf("render progress HTML: %w", err)
	}

	stamped := htmlkit.InjectBuildStamp(buf.Bytes(), string(catalog.PresetProgress), sourceHash)
	return stamped, sourceFiles, nil
}

func buildTemplateData(cfg progressConfig, sourceHash string, styleBlock string) templateData {
	var filteredPhases []progressPhase
	var done, current, next []viewItem

	for _, phase := range cfg.Phases {
		var kept []viewItem
		for _, item := range phase.Items {
			if item.Status == "dropped" {
				continue
			}
			item.Phase = phase.Title
			kept = append(kept, item)
			switch item.Status {
			case "done":
				done = append(done, item)
			case "blocked", "active":
				current = append(current, item)
			case "next":
				next = append(next, item)
			}
		}
		filteredPhases = append(filteredPhases, progressPhase{
			ID:    phase.ID,
			Title: phase.Title,
			Items: kept,
		})
	}

	currentPhaseIdx := -1
	for _, wantStatus := range []string{"active", "blocked", "next"} {
		for idx, phase := range filteredPhases {
			matched := false
			for _, item := range phase.Items {
				if item.Status == wantStatus {
					matched = true
					break
				}
			}
			if matched {
				currentPhaseIdx = idx
				break
			}
		}
		if currentPhaseIdx >= 0 {
			break
		}
	}

	var segments []viewSegment
	for idx, phase := range filteredPhases {
		if len(phase.Items) == 0 {
			continue
		}
		complete := 0
		for _, item := range phase.Items {
			if item.Status == "done" {
				complete++
			}
		}
		segments = append(segments, viewSegment{
			Title:     phase.Title,
			Complete:  complete,
			Total:     len(phase.Items),
			IsCurrent: idx == currentPhaseIdx,
		})
	}

	total := len(done) + len(current) + len(next)
	percent := 0
	if total > 0 {
		percent = (len(done) * 100) / total
	}

	return templateData{
		Title:      cfg.Title,
		Lang:       cfg.Lang,
		Goal:       cfg.Goal,
		UpdatedAt:  cfg.UpdatedAt,
		Status:     cfg.Status,
		SourceHash: sourceHash,
		StyleBlock: styleBlock,
		Labels:     labelsForLang(cfg.Lang),
		DoneCount:  len(done),
		TotalCount: total,
		Percent:    percent,
		Segments:   segments,
		Decisions:  cfg.Decisions,
		Done:       done,
		Current:    current,
		Next:       next,
	}
}

func hasProgressPresetAttr(htmlBytes []byte) bool {
	z := html.NewTokenizer(bytes.NewReader(htmlBytes))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return false
		}
		if tt == html.StartTagToken {
			name, hasAttr := z.TagName()
			if strings.EqualFold(string(name), "html") {
				for hasAttr {
					k, v, more := z.TagAttr()
					hasAttr = more
					if strings.EqualFold(string(k), "data-blueprint-preset") && string(v) == "progress" {
						return true
					}
				}
				return false
			}
		}
	}
}

func writeProgressOutput(projectRoot string, sourceFiles []string, outputFile string, content []byte) error {
	outDir := filepath.Dir(outputFile)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}

	rootReal, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return err
	}
	if info, lerr := os.Lstat(outputFile); lerr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("output must not be a symbolic link: %s", outputFile)
		}
		outReal, rerr := filepath.EvalSymlinks(outputFile)
		if rerr != nil {
			return rerr
		}
		for _, src := range sourceFiles {
			srcReal, serr := filepath.EvalSymlinks(filepath.Join(rootReal, filepath.FromSlash(src)))
			if serr == nil && srcReal == outReal {
				return fmt.Errorf("output must not overwrite source file %s", src)
			}
		}
	} else if !errors.Is(lerr, fs.ErrNotExist) {
		return lerr
	}

	outRoot, err := workspace.OpenSafeRoot(outDir)
	if err != nil {
		return err
	}
	defer outRoot.Close()
	return workspace.AtomicWrite(outRoot, filepath.Base(outputFile), content, 0o644)
}

func readRegularHostFile(targetPath string) ([]byte, error) {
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
