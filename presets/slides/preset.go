package slides

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/llmskit"
	"github.com/samzong/blueprint/internal/workspace"
	xnethtml "golang.org/x/net/html"
)

type Handler struct{}

func init() { catalog.Register(Handler{}) }

func (Handler) Spec() catalog.KindSpec {
	return catalog.KindSpec{
		ID:         catalog.KindSlides,
		Compilable: true,
		Summary:    "16:9 stage presentation deck powered by Reveal.js",
	}
}

func (Handler) Init(ctx catalog.BuildContext) (catalog.InitResult, error) {
	root, err := workspace.OpenSafeRoot(ctx.ProjectRoot)
	if err != nil {
		return catalog.InitResult{}, err
	}
	defer root.Close()
	if _, err := root.Lstat("src/slides.json"); err == nil {
		return catalog.InitResult{
			EntryPath: filepath.Join(ctx.ProjectRoot, "index.html"),
			Adopted:   true,
		}, nil
	} else if !os.IsNotExist(err) {
		return catalog.InitResult{}, err
	}
	if err := root.MkdirAll("src", 0755); err != nil {
		return catalog.InitResult{}, err
	}
	srcRoot, err := workspace.OpenDirectory(root, "src")
	if err != nil {
		return catalog.InitResult{}, err
	}
	defer srcRoot.Close()
	title := filepath.Base(ctx.ProjectRoot)
	if title == "" || title == "." {
		title = "Presentation"
	}
	starterConfig, _ := json.MarshalIndent(map[string]any{
		"title": title,
		"lang":  "en",
	}, "", "  ")
	if err := writeIfAbsent(srcRoot, "slides.json", append(starterConfig, '\n')); err != nil {
		return catalog.InitResult{}, err
	}
	starterSlides := "<section>\n  <h1>" + title + "</h1>\n  <p>Edit src/slides.html and run blueprint build.</p>\n</section>\n"
	if err := writeIfAbsent(srcRoot, "slides.html", []byte(starterSlides)); err != nil {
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

func (Handler) Build(ctx catalog.BuildContext) (string, error) {
	return buildSlides(ctx)
}

func (Handler) Check(ctx catalog.CheckContext) error {
	content := ctx.HTML
	if len(content) == 0 {
		entry := ctx.EntryPath
		if entry == "" {
			entry = filepath.Join(ctx.ProjectRoot, "index.html")
		} else if !filepath.IsAbs(entry) {
			entry = filepath.Join(ctx.ProjectRoot, entry)
		}
		data, err := os.ReadFile(entry)
		if err != nil {
			return err
		}
		content = data
	}
	z := xnethtml.NewTokenizer(bytes.NewReader(content))
	foundDeps := false
	for {
		tt := z.Next()
		if tt == xnethtml.ErrorToken {
			break
		}
		if tt == xnethtml.StartTagToken {
			t := z.Token()
			if t.Data != "html" {
				continue
			}
			for _, a := range t.Attr {
				if a.Key == "data-blueprint-dependencies" {
					foundDeps = true
				}
			}
			break
		}
	}
	if !foundDeps {
		return fmt.Errorf("slides: missing build metadata; rebuild with blueprint build")
	}
	hash, err := computeSourceHashForEntry(ctx.ProjectRoot, content)
	if err != nil {
		return err
	}
	if !htmlkit.VerifyFastCheck(content, string(catalog.KindSlides), hash) {
		return fmt.Errorf("slides: sources changed or output was modified; rebuild with blueprint build")
	}
	if ctx.EntryPath != "" && strings.EqualFold(filepath.Base(ctx.EntryPath), "index.html") {
		entry := ctx.EntryPath
		if !filepath.IsAbs(entry) {
			entry = filepath.Join(ctx.ProjectRoot, entry)
		}
		outDir := filepath.Dir(entry)
		outRoot, err := workspace.OpenSafeRoot(outDir)
		if err != nil {
			return err
		}
		defer outRoot.Close()
		expectedOutputs := htmlkit.InspectOutputsMeta(content)
		for _, companion := range []string{"llms.txt", "llms-full.txt"} {
			data, err := workspace.ReadRegularFile(outRoot, companion, 0)
			if err != nil {
				return fmt.Errorf("slides: missing or unreadable %s; rebuild with blueprint build: %w", companion, err)
			}
			if err := llmskit.ValidateCompanion(companion, data); err != nil {
				return fmt.Errorf("slides: %w", err)
			}
			if expectedHash, ok := expectedOutputs[companion]; ok && sha256Hex(data) != expectedHash {
				return fmt.Errorf("slides: %s was modified; remove it or rebuild with blueprint build", companion)
			}
		}
	}
	return nil
}

func (Handler) SourceHash(projectRoot string) (string, error) {
	entryPath := filepath.Join(projectRoot, "index.html")
	content, err := os.ReadFile(entryPath)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return computeSourceHashForEntry(projectRoot, content)
}
