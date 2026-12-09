package slides

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/llmskit"
	"github.com/samzong/blueprint/internal/workspace"
	xnethtml "golang.org/x/net/html"
)

func renderDocument(d Document, includeCompanions bool) []byte {
	var b bytes.Buffer
	b.WriteString("<!DOCTYPE html>\n<html lang=\"")
	b.WriteString(html.EscapeString(d.Config.Lang))
	b.WriteString("\" data-blueprint-kind=\"slides\" data-blueprint-source-sha256=\"")
	b.WriteString(html.EscapeString(d.Hash))
	b.WriteString("\" data-blueprint-dependencies=\"")
	b.WriteString(html.EscapeString(d.Dependencies))
	b.WriteString("\"")
	if d.ThemeID != "" {
		b.WriteString(" data-blueprint-theme=\"")
		b.WriteString(html.EscapeString(d.ThemeID))
		b.WriteString("\"")
	}
	b.WriteString(">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<link rel=\"icon\" href=\"data:,\">\n<title>")
	b.WriteString(html.EscapeString(d.Config.Title))
	b.WriteString("</title>\n")
	if includeCompanions {
		b.WriteString("<link rel=\"alternate\" type=\"text/markdown\" title=\"LLMs Summary\" href=\"./llms.txt\">\n<link rel=\"alternate\" type=\"text/markdown\" title=\"LLMs Full\" href=\"./llms-full.txt\">\n")
	}
	if d.ThemeMetadata != "" {
		b.WriteString("<meta name=\"blueprint:theme\" content=\"")
		b.WriteString(html.EscapeString(d.ThemeMetadata))
		b.WriteString("\">\n")
	}
	for _, css := range d.CSS {
		if strings.TrimSpace(css) == "" {
			continue
		}
		b.WriteString("<style>")
		b.WriteString(css)
		b.WriteString("</style>\n")
	}
	b.WriteString("</head>\n<body>\n")
	if d.Brand.Label != "" || len(d.Brand.Logos) > 0 || d.Config.BrandTagline != "" {
		b.WriteString("<header class=\"bp-brand\">")
		for _, logo := range d.Brand.Logos {
			b.WriteString("<img src=\"")
			b.WriteString(html.EscapeString(logo.Src))
			b.WriteString("\" alt=\"")
			b.WriteString(html.EscapeString(logo.Alt))
			b.WriteString("\">")
		}
		if d.Config.BrandURL != "" {
			b.WriteString("<a href=\"")
			b.WriteString(html.EscapeString(d.Config.BrandURL))
			b.WriteString("\">")
			b.WriteString(html.EscapeString(d.Brand.Label))
			b.WriteString("</a>")
		} else if d.Brand.Label != "" {
			b.WriteString("<span>")
			b.WriteString(html.EscapeString(d.Brand.Label))
			b.WriteString("</span>")
		}
		if d.Config.BrandTagline != "" {
			b.WriteString("<span>")
			b.WriteString(html.EscapeString(d.Config.BrandTagline))
			b.WriteString("</span>")
		}
		b.WriteString("</header>\n")
	}
	b.WriteString("<div class=\"reveal\"><div class=\"slides\">")
	b.WriteString(d.Content)
	b.WriteString("</div></div>\n")
	if len(d.Locales) > 1 {
		b.WriteString("<nav class=\"bp-languages\" aria-label=\"Language\">")
		for _, locale := range d.Locales {
			b.WriteString("<button type=\"button\" data-slides-switch=\"")
			b.WriteString(html.EscapeString(locale.Lang))
			b.WriteString("\" aria-pressed=\"")
			b.WriteString(fmt.Sprint(locale.Lang == d.Config.Lang))
			b.WriteString("\">")
			b.WriteString(html.EscapeString(locale.Label))
			b.WriteString("</button>")
		}
		b.WriteString("</nav>\n")
	}
	for _, locale := range d.Locales {
		b.WriteString("<template data-slides-lang=\"")
		b.WriteString(html.EscapeString(locale.Lang))
		b.WriteString("\" data-slides-title=\"")
		b.WriteString(html.EscapeString(locale.Title))
		b.WriteString("\">")
		b.WriteString(locale.Content)
		b.WriteString("</template>\n")
	}
	if d.Config.Date != "" || d.Config.Footer != "" {
		b.WriteString("<footer class=\"bp-footer\"><span>")
		b.WriteString(html.EscapeString(d.Config.Footer))
		b.WriteString("</span><time>")
		b.WriteString(html.EscapeString(d.Config.Date))
		b.WriteString("</time></footer>\n")
	}
	for _, script := range d.Scripts {
		b.WriteString("<script>")
		b.WriteString(script)
		b.WriteString("</script>\n")
	}
	b.WriteString("</body>\n</html>\n")
	return b.Bytes()
}

func validateHTML(content []byte) error {
	if err := htmlkit.CheckDocumentBasics("slides", content); err != nil {
		return err
	}
	if _, err := htmlkit.CheckExternalHTML("slides", content, false); err != nil {
		return err
	}
	z := xnethtml.NewTokenizer(bytes.NewReader(content))
	for {
		tt := z.Next()
		if tt == xnethtml.ErrorToken {
			break
		}
		if tt == xnethtml.StartTagToken {
			t := z.Token()
			if t.Data == "style" {
				if z.Next() == xnethtml.TextToken && !portableCSS(z.Text()) {
					return fmt.Errorf("slides: non-portable CSS")
				}
			}
		}
	}
	return nil
}

func buildSlides(ctx catalog.BuildContext) (string, error) {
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
	cfg, err := loadConfig(root)
	if err != nil {
		return "", err
	}
	brand, err := cfg.readBrand()
	if err != nil {
		return "", fmt.Errorf("slides: brand: %w", err)
	}
	if cfg.BrandLogo != "" {
		brand.Logos = append(brand.Logos, Logo{Src: cfg.BrandLogo})
	}
	d := Document{Config: cfg, Brand: brand}
	var sourceCSS, themeJS string
	d.ThemeID, sourceCSS, themeJS, d.ThemeMetadata, err = resolveTheme(ctx, cfg)
	if err != nil {
		return "", err
	}
	d.CSS = []string{runtimeCSS(), sourceCSS}
	if style, err := readFile(root, "src/style.css"); err == nil {
		if !portableCSS(style) {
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
	var extra []string
	compile := func(name string) (string, error) {
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return "", fmt.Errorf("%s: locale source must stay inside src", name)
		}
		raw, err := readFile(root, "src/"+name)
		if err != nil {
			return "", err
		}
		fragment, err := compileFragment(raw)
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
	d.Locales = append([]Locale(nil), cfg.Locales...)
	if len(d.Locales) == 0 {
		d.Locales = []Locale{{Lang: cfg.Lang, Label: cfg.Lang, Source: "slides.html", Title: cfg.Title}}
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
			l.Source = "slides.html"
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
	d.Scripts = []string{readAsset("vendor/reveal/reveal.js"), readAsset("vendor/reveal/notes.js"), revealScript}
	if themeJS != "" {
		d.Scripts = append(d.Scripts, themeJS)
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
	files, err := sourceFiles(root, extra)
	if err != nil {
		return "", err
	}
	d.Hash, err = htmlkit.ComputeSourceHash(ctx.ProjectRoot, files)
	if err != nil {
		return "", err
	}
	deps, _ := json.Marshal(extra)
	d.Dependencies = string(deps)
	output := ctx.OutputPath
	if output == "" {
		output = "index.html"
	}
	emitCompanions := strings.EqualFold(filepath.Base(output), "index.html")
	rendered := renderDocument(d, emitCompanions)
	if err := validateHTML(rendered); err != nil {
		return "", err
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
	if !emitCompanions {
		stamped := htmlkit.InjectBuildStamp(rendered, string(catalog.KindSlides), d.Hash)
		if err := workspace.AtomicWrite(parent, filepath.Base(output), stamped, 0644); err != nil {
			return "", err
		}
		return output, nil
	}
	if err := validateWriteTargets(ctx.ProjectRoot, files, output); err != nil {
		return "", err
	}
	deckLocales := make([]llmskit.SlidesLocale, 0, len(d.Locales))
	for _, loc := range d.Locales {
		deckLocales = append(deckLocales, llmskit.SlidesLocale{
			Lang:  loc.Lang,
			Label: loc.Label,
			Title: loc.Title,
			HTML:  loc.Content,
		})
	}
	llmsIndex, llmsFull, err := llmskit.FromSlides(llmskit.SlidesDeck{
		Title:        d.Config.Title,
		Lang:         d.Config.Lang,
		Date:         d.Config.Date,
		Footer:       d.Config.Footer,
		BrandLabel:   d.Brand.Label,
		BrandTagline: d.Config.BrandTagline,
		BrandURL:     d.Config.BrandURL,
		Locales:      deckLocales,
	})
	if err != nil {
		return "", err
	}
	llmsTxtBytes := []byte(llmsIndex)
	llmsFullBytes := []byte(llmsFull)
	withOutputs := htmlkit.InjectOutputsMeta(rendered, map[string]string{
		"llms.txt":      sha256Hex(llmsTxtBytes),
		"llms-full.txt": sha256Hex(llmsFullBytes),
	})
	stamped := htmlkit.InjectBuildStamp(withOutputs, string(catalog.KindSlides), d.Hash)
	if err := workspace.AtomicWrite(parent, filepath.Base(output), stamped, 0644); err != nil {
		return "", err
	}
	if err := workspace.AtomicWrite(parent, "llms.txt", llmsTxtBytes, 0644); err != nil {
		return "", err
	}
	if err := workspace.AtomicWrite(parent, "llms-full.txt", llmsFullBytes, 0644); err != nil {
		return "", err
	}
	return output, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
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

func computeSourceHashForEntry(projectRoot string, content []byte) (string, error) {
	var dependencies []string
	if len(content) > 0 {
		z := xnethtml.NewTokenizer(bytes.NewReader(content))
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
						if err := json.Unmarshal([]byte(a.Val), &dependencies); err != nil {
							return "", err
						}
					}
				}
				break
			}
		}
	}
	for _, name := range dependencies {
		if !filepath.IsLocal(filepath.FromSlash(name)) || strings.HasPrefix(name, ".git/") {
			return "", fmt.Errorf("slides: invalid source dependency")
		}
	}
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	files, err := sourceFiles(root, dependencies)
	if err != nil {
		return "", err
	}
	return htmlkit.ComputeSourceHash(projectRoot, files)
}
