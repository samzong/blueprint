package bundler

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

type InlineBundleOptions struct {
	ProjectRoot string
	EntryPath   string
	SourceCode  []byte
	Title       string
	Lang        string
	ThemeCSS    string
	ExtraCSS    string
	Minify      bool
}

type AppBundleOptions struct {
	ProjectRoot string
	EntryPath   string
	OutDir      string
	Title       string
	Lang        string
	ThemeCSS    string
	ExtraCSS    string
	PublicDir   string
	Minify      bool
}

type BundleResult struct {
	OutDir      string
	EntryHTML   string
	JSRelPath   string
	CSSRelPath  string
	SourceFiles []string
}

type Diagnostic struct {
	File    string
	Line    int
	Column  int
	Message string
}

type CompileError struct{ Diagnostics []Diagnostic }

func (e *CompileError) Error() string {
	lines := make([]string, len(e.Diagnostics))
	for i, d := range e.Diagnostics {
		lines[i] = fmt.Sprintf("%s:%d:%d: %s", d.File, d.Line, d.Column, d.Message)
	}
	return strings.Join(lines, "\n")
}

type compiled struct {
	js        []byte
	css       []byte
	sources   [][]byte
	files     []string
	externals []string
	importMap map[string]string
}

func compile(ctx context.Context, project, entry string, source []byte, minify bool) (*compiled, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	files, err := openProject(project)
	if err != nil {
		return nil, err
	}
	defer files.root.Close()
	if entry == "" {
		entry = "main.tsx"
	}
	if !filepath.IsAbs(entry) {
		entry = filepath.Join(files.path, entry)
	}
	rel, err := files.relative(entry)
	if err != nil {
		return nil, err
	}
	entry = filepath.Join(files.path, rel)
	options := api.BuildOptions{
		AbsWorkingDir: files.path,
		Bundle:        true, Write: false, Format: api.FormatESModule,
		Platform: api.PlatformBrowser, Target: api.ES2022,
		JSX: api.JSXAutomatic, JSXImportSource: "react",
		Outfile:  filepath.Join(files.path, ".blueprint-bundle", "app.js"),
		LogLevel: api.LogLevelSilent, Charset: api.CharsetUTF8,
		LegalComments:    api.LegalCommentsInline,
		MinifyWhitespace: minify, MinifyIdentifiers: minify, MinifySyntax: minify,
		ResolveExtensions: []string{".tsx", ".ts", ".jsx", ".js", ".mjs", ".json", ".css"},
		Define:            map[string]string{"process.env.NODE_ENV": `"production"`},
	}
	if err = files.metadata(entry); err != nil {
		return nil, err
	}
	config, raw, err := files.config()
	if err != nil {
		return nil, err
	}
	options.TsconfigRaw = raw
	options.Plugins = []api.Plugin{files.plugin(ctx, config)}
	if source != nil {
		options.Stdin = &api.StdinOptions{Contents: string(source), ResolveDir: filepath.Dir(entry), Sourcefile: entry, Loader: loader(entry)}
		files.record(entry, source)
	} else {
		options.EntryPoints = []string{entry}
	}
	build, contextErr := api.Context(options)
	if contextErr != nil {
		return nil, files.diagnostics(contextErr.Errors)
	}
	defer build.Dispose()
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-ctx.Done():
			build.Cancel()
		case <-finished:
		}
	}()
	result := build.Rebuild()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if len(result.Errors) != 0 {
		return nil, files.diagnostics(result.Errors)
	}
	out := &compiled{}
	for _, file := range result.OutputFiles {
		switch filepath.Ext(file.Path) {
		case ".js":
			out.js = file.Contents
		case ".css":
			out.css = file.Contents
		}
	}
	out.files, out.sources, out.externals = files.snapshot()
	out.importMap = buildImportMap(out.externals, files.packageVersions())
	return out, nil
}

func (p *projectFiles) diagnostics(messages []api.Message) error {
	out := &CompileError{}
	for _, message := range messages {
		d := Diagnostic{File: "<build>", Message: message.Text}
		if loc := message.Location; loc != nil {
			path := configPath(p.path, loc.File, p.path)
			if err := p.contained(path); err != nil {
				d.Message = "module metadata is unavailable inside ProjectRoot"
			} else {
				d.File, d.Line, d.Column = loc.File, loc.Line, loc.Column+1
			}
		}
		out.Diagnostics = append(out.Diagnostics, d)
	}
	return out
}

func loader(path string) api.Loader {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".tsx":
		return api.LoaderTSX
	case ".ts":
		return api.LoaderTS
	case ".jsx":
		return api.LoaderJSX
	case ".js", ".mjs", ".cjs":
		return api.LoaderJS
	case ".json":
		return api.LoaderJSON
	case ".css":
		return api.LoaderCSS
	case ".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".ico", ".woff", ".woff2", ".ttf", ".otf":
		return api.LoaderDataURL
	default:
		return api.LoaderNone
	}
}

func BundleInlineHTML(ctx context.Context, opts InlineBundleOptions) ([]byte, error) {
	out, err := compile(ctx, opts.ProjectRoot, opts.EntryPath, opts.SourceCode, opts.Minify)
	if err != nil {
		return nil, err
	}
	css := combinedCSS(out, opts.ThemeCSS, opts.ExtraCSS)
	return inlineHTML(opts.Title, opts.Lang, css, out.js, out.importMap), nil
}

func combinedCSS(out *compiled, theme, extra string) string {
	return BaseTokensCSS() + "\n" + theme + "\n" + string(out.css) + "\n" + extra
}
