package architecture

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/version"
	"github.com/samzong/blueprint/internal/workspace"
)

//go:embed architecture.css
var architectureBaseCSS string

type Preset struct{}

func New() *Preset {
	return &Preset{}
}

func init() {
	catalog.Register(New())
}

func (p *Preset) Spec() catalog.PresetSpec {
	return catalog.PresetSpec{
		ID:                 catalog.PresetArchitecture,
		Delivery:           catalog.KindStaticSingle,
		SupportsUserTheme:  false,
		SupportsOutputFlag: true,
		CompiledSources:    []string{"src/diagram.svg"},
		Summary:            "Self-contained SVG architecture diagram viewer with PNG and SVG export",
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

	htmlBytes, sourceFiles, err := compileArchitecture(projectRoot)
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

	var protected []protectedInput
	for _, rel := range sourceFiles {
		protected = append(protected, protectedInput{
			path:  filepath.Join(projectRoot, filepath.FromSlash(rel)),
			label: rel,
		})
	}
	if err := writeProtectedOutput(protected, entryFile, htmlBytes); err != nil {
		return "", err
	}

	if isInsideDir(projectRoot, entryFile) {
		createdWith := ctx.Version
		if strings.TrimSpace(createdWith) == "" {
			createdWith = version.Version
		}
		if _, err := workspace.RecordProject(projectRoot, catalog.PresetArchitecture, entryFile, createdWith); err != nil {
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

	htmlBytes, sourceFiles, err := compileArchitecture(projectRoot)
	if err != nil {
		return catalog.SiteOutput{}, err
	}

	var protected []protectedInput
	for _, rel := range sourceFiles {
		protected = append(protected, protectedInput{
			path:  filepath.Join(projectRoot, filepath.FromSlash(rel)),
			label: rel,
		})
	}
	entryFile := filepath.Join(dstAbs, "index.html")
	if err := writeProtectedOutput(protected, entryFile, htmlBytes); err != nil {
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
			return fmt.Errorf("architecture check requires HTML or EntryPath")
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
	if !hasArchitecturePresetAttr(htmlBytes) {
		return fmt.Errorf("%s: missing data-blueprint-preset=\"architecture\"", entryName)
	}

	extractedSVG, err := extractDiagramSVG(htmlBytes, entryName)
	if err != nil {
		return err
	}
	entrySource, err := parseDiagramSource(extractedSVG, entryName)
	if err != nil {
		return err
	}

	if ctx.ProjectRoot != "" {
		projectRoot, err := filepath.Abs(ctx.ProjectRoot)
		if err != nil {
			return err
		}
		canonical, sourceFiles, err := loadArchitectureSource(projectRoot)
		if err != nil {
			return err
		}
		if entrySource.SVG != canonical.SVG {
			return fmt.Errorf("%s: architecture entry is stale; run blueprint create architecture again", entryName)
		}
		sourceHash, err := htmlkit.ComputeSourceHash(projectRoot, sourceFiles)
		if err != nil {
			return err
		}
		if !htmlkit.VerifyFastCheck(htmlBytes, string(catalog.PresetArchitecture), sourceHash) {
			return fmt.Errorf("%s: stale or tampered architecture build stamp; rebuild with blueprint create architecture", entryName)
		}
	}

	return nil
}

func loadArchitectureSource(projectRoot string) (diagramSource, []string, error) {
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return diagramSource{}, nil, err
	}
	defer root.Close()

	raw, err := workspace.ReadRegularFile(root, "src/diagram.svg", 0)
	if err != nil {
		return diagramSource{}, nil, fmt.Errorf("src/diagram.svg: %w", err)
	}
	src, err := parseDiagramSource(raw, filepath.Join(projectRoot, "src", "diagram.svg"))
	if err != nil {
		return diagramSource{}, nil, err
	}

	sourceFiles := []string{"src/diagram.svg"}
	if _, lerr := root.Lstat("src/style.css"); lerr == nil {
		sourceFiles = append(sourceFiles, "src/style.css")
	} else if !errors.Is(lerr, fs.ErrNotExist) {
		return diagramSource{}, nil, lerr
	}

	return src, sourceFiles, nil
}

func compileArchitecture(projectRoot string) ([]byte, []string, error) {
	src, sourceFiles, err := loadArchitectureSource(projectRoot)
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

	sourceHash, err := htmlkit.ComputeSourceHash(projectRoot, sourceFiles)
	if err != nil {
		return nil, nil, err
	}

	styleParts := []string{strings.TrimSpace(architectureBaseCSS)}
	if strings.TrimSpace(customCSS) != "" {
		styleParts = append(styleParts, strings.TrimSpace(customCSS))
	}
	styleBlock := "<style>\n" + strings.Join(styleParts, "\n") + "\n</style>"

	scriptCode := fmt.Sprintf(`<script>
const diagram=document.querySelector("[%s]");
const source=()=>new XMLSerializer().serializeToString(diagram);
const save=(blob,name)=>{const link=document.createElement("a");link.href=URL.createObjectURL(blob);link.download=name;link.click();setTimeout(()=>URL.revokeObjectURL(link.href),0)};
document.querySelector('[data-download="svg"]').addEventListener("click",()=>save(new Blob([source()],{type:"image/svg+xml"}),"architecture.svg"));
document.querySelector('[data-download="png"]').addEventListener("click",()=>{const image=new Image();const url=URL.createObjectURL(new Blob([source()],{type:"image/svg+xml"}));image.onload=()=>{const canvas=document.createElement("canvas");canvas.width=%d;canvas.height=%d;canvas.getContext("2d").drawImage(image,0,0);canvas.toBlob(blob=>{URL.revokeObjectURL(url);if(blob)save(blob,"architecture.png")},"image/png")};image.src=url});
</script>`, sourceMarker, src.Width, src.Height)

	var buf bytes.Buffer
	err = architecturePage(templateData{
		Title:      src.Title,
		Width:      src.Width,
		Height:     src.Height,
		SourceHash: sourceHash,
		StyleBlock: styleBlock,
		DiagramSVG: src.SVG,
		ScriptCode: scriptCode,
	}).Render(context.Background(), &buf)
	if err != nil {
		return nil, nil, fmt.Errorf("render architecture HTML: %w", err)
	}

	stamped := htmlkit.InjectBuildStamp(buf.Bytes(), string(catalog.PresetArchitecture), sourceHash)
	return stamped, sourceFiles, nil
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
