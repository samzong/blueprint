package shell

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h/templ"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/i18n"
	"github.com/samzong/blueprint/internal/workspace"
)

type Renderer func(Document) templ.Component

func Build(ctx catalog.BuildContext, id, source string, render Renderer) (string, error) {
	projectRoot, err := filepath.Abs(ctx.ProjectRoot)
	if err != nil {
		return "", err
	}
	ctx.ProjectRoot, err = filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", err
	}
	root, err := workspace.OpenSafeRoot(ctx.ProjectRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	cfg, err := Load(root, id)
	if err != nil {
		return "", err
	}
	brand, err := cfg.ReadBrand()
	if err != nil {
		return "", fmt.Errorf("%s: brand: %w", id, err)
	}
	if cfg.BrandLogo != "" {
		brand.Logos = append(brand.Logos, Logo{Src: cfg.BrandLogo})
	}
	d := Document{ID: id, Config: cfg, Brand: brand}
	var sourceCSS string
	d.ThemeID, sourceCSS, d.ThemeMetadata, err = Theme(ctx, cfg, id)
	if err != nil {
		return "", err
	}
	d.CSS = []string{RuntimeCSS(id), BaseCSS, sourceCSS}
	if style, err := Read(root, "src/style.css"); err == nil {
		if !PortableCSS(style) {
			return "", fmt.Errorf("src/style.css: external URLs and imports are not portable")
		}
		if strings.Contains(strings.ToLower(string(style)), "</style") {
			return "", fmt.Errorf("src/style.css: unexpected closing style tag")
		}
		d.CSS = append(d.CSS, string(style))
	} else if !os.IsNotExist(err) {
		return "", err
	}
	roots := []string{filepath.Join(ctx.ProjectRoot, "src")}
	if id == "pitch" {
		roots = append(roots, ctx.ProjectRoot)
	}
	var extra []string
	compile := func(name string) (string, error) {
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return "", fmt.Errorf("%s: locale source must stay inside src", name)
		}
		raw, err := Read(root, "src/"+name)
		if err != nil {
			return "", err
		}
		fragment, err := Fragment(raw, id, cfg.SlideNumbers == nil || *cfg.SlideNumbers)
		if err != nil {
			return "", err
		}
		inlined, refs, err := htmlkit.InlineLocalImages([]byte(fragment), append([]string{filepath.Join(ctx.ProjectRoot, "src", filepath.Dir(name))}, roots...))
		if err != nil {
			return "", err
		}
		extra = append(extra, refs...)
		return string(inlined), nil
	}
	if id == "slides" {
		d.Locales = append([]Locale(nil), cfg.Locales...)
		if len(d.Locales) == 0 {
			d.Locales = []Locale{{Lang: cfg.Lang, Label: cfg.Lang, Source: source, Title: cfg.Title}}
		}
		seen := map[string]bool{}
		active := false
		for i := range d.Locales {
			l := &d.Locales[i]
			if l.Lang == "" || seen[l.Lang] {
				return "", fmt.Errorf("slides: locale languages must be nonempty and unique")
			}
			seen[l.Lang] = true
			if l.Label == "" {
				l.Label = l.Lang
			}
			if l.Title == "" {
				l.Title = cfg.Title
			}
			if l.Source == "" {
				l.Source = source
			}
			l.Content, err = compile(l.Source)
			if err != nil {
				return "", err
			}
			if l.Lang == cfg.Lang {
				d.Content = l.Content
				d.Config.Title = l.Title
				active = true
			}
		}
		if !active {
			return "", fmt.Errorf("slides: locales must include the configured language %q", cfg.Lang)
		}
		d.Scripts = []string{Asset("vendor/reveal/reveal.js"), Asset("vendor/reveal/notes.js"), RevealScript}
	} else {
		d.Content, err = compile(source)
		if err != nil {
			return "", err
		}
		unit := "section"
		if id == "briefing" {
			unit = "page"
		}
		labels, _ := json.Marshal(i18n.DeckLabels(cfg.Lang, unit))
		d.Labels = string(labels)
		d.Scripts = []string{Asset("runtime/deck.js")}
	}
	for i := range d.Brand.Logos {
		markup := `<img src="` + html.EscapeString(d.Brand.Logos[i].Src) + `">`
		inlined, refs, err := htmlkit.InlineLocalImages([]byte(markup), roots)
		if err != nil {
			return "", err
		}
		extra = append(extra, refs...)
		start := bytes.Index(inlined, []byte(`src="`)) + 5
		end := bytes.IndexByte(inlined[start:], '"')
		d.Brand.Logos[i].Src = html.UnescapeString(string(inlined[start : start+end]))
	}
	for i, path := range extra {
		rel, err := filepath.Rel(ctx.ProjectRoot, path)
		if err != nil {
			return "", err
		}
		extra[i] = filepath.ToSlash(rel)
	}
	files, err := SourceFiles(root, extra)
	if err != nil {
		return "", err
	}
	d.Hash, err = htmlkit.ComputeSourceHash(ctx.ProjectRoot, files)
	if err != nil {
		return "", err
	}
	deps, _ := json.Marshal(extra)
	d.Dependencies = string(deps)
	var out bytes.Buffer
	runCtx := ctx.Context
	if runCtx == nil {
		runCtx = context.Background()
	}
	if err := render(d).Render(runCtx, &out); err != nil {
		return "", err
	}
	if err := Validate(out.Bytes(), id); err != nil {
		return "", err
	}
	output := ctx.OutputPath
	if output == "" {
		output = "index.html"
	}
	if !filepath.IsAbs(output) {
		if !filepath.IsLocal(output) {
			return "", fmt.Errorf("output: relative paths must stay inside the project")
		}
		output = filepath.Join(ctx.ProjectRoot, output)
	}
	projectInfo, err := root.Stat(".")
	if err != nil {
		return "", err
	}
	var parent *os.Root
	for ancestor := filepath.Dir(output); ; ancestor = filepath.Dir(ancestor) {
		info, statErr := os.Stat(ancestor)
		if statErr == nil && os.SameFile(projectInfo, info) {
			relative, relErr := filepath.Rel(ancestor, output)
			if relErr != nil {
				return "", relErr
			}
			parent, err = outputDirectory(root, filepath.Dir(relative))
			output = filepath.Join(ctx.ProjectRoot, relative)
			break
		}
		if statErr != nil && !os.IsNotExist(statErr) {
			return "", statErr
		}
		if filepath.Dir(ancestor) == ancestor {
			err = os.MkdirAll(filepath.Dir(output), 0755)
			if err == nil {
				parent, err = workspace.OpenSafeRoot(filepath.Dir(output))
			}
			break
		}
	}
	if err != nil {
		return "", err
	}
	defer parent.Close()
	if err := workspace.AtomicWrite(parent, filepath.Base(output), htmlkit.InjectBuildStamp(out.Bytes(), id, d.Hash), 0644); err != nil {
		return "", err
	}
	return output, nil
}

func Stage(ctx catalog.BuildContext, dst, id, source string, render Renderer) (catalog.SiteOutput, error) {
	ctx.OutputPath = filepath.Join(dst, "index.html")
	if !filepath.IsAbs(ctx.OutputPath) {
		absolute, err := filepath.Abs(ctx.OutputPath)
		if err != nil {
			return catalog.SiteOutput{}, err
		}
		ctx.OutputPath = absolute
	}
	_, err := Build(ctx, id, source, render)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	return catalog.SiteOutput{RootDir: dst, EntryFile: filepath.Join(dst, "index.html"), SingleFile: true}, nil
}

func outputDirectory(root *os.Root, name string) (*os.Root, error) {
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	for _, segment := range strings.Split(filepath.Clean(name), string(filepath.Separator)) {
		if segment == "." {
			continue
		}
		if err := current.Mkdir(segment, 0755); err != nil && !os.IsExist(err) {
			current.Close()
			return nil, err
		}
		next, err := workspace.OpenDirectory(current, segment)
		current.Close()
		if err != nil {
			return nil, err
		}
		current = next
	}
	return current, nil
}
