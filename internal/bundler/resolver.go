package bundler

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/evanw/esbuild/pkg/api"
	blueprint "github.com/samzong/blueprint"
)

type projectFiles struct {
	path    string
	rawPath string
	root    *os.Root
	mu      sync.Mutex
	sources map[string][]byte
}

func openProject(path string) (*projectFiles, error) {
	if path == "" {
		path = "."
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	rawPath := path
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	return &projectFiles{path: path, rawPath: rawPath, root: root, sources: map[string][]byte{}}, nil
}

func (p *projectFiles) relative(path string) (string, error) {
	rel, err := filepath.Rel(p.path, path)
	if err != nil || !filepath.IsLocal(rel) {
		rel, err = filepath.Rel(p.rawPath, path)
	}
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("path escapes ProjectRoot: %s", path)
	}
	return rel, nil
}

func (p *projectFiles) read(path string) ([]byte, error) {
	rel, err := p.relative(path)
	if err != nil {
		return nil, err
	}
	data, err := p.root.ReadFile(rel)
	if err != nil {
		return nil, fmt.Errorf("read project file %s: %w", rel, err)
	}
	p.record(filepath.Join(p.path, rel), data)
	return data, nil
}

func (p *projectFiles) metadata(path string) error {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		for _, name := range []string{"package.json", "tsconfig.json", "jsconfig.json"} {
			_, err := p.read(filepath.Join(dir, name))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		if dir == p.path {
			return nil
		}
		if _, err := p.relative(filepath.Dir(dir)); err != nil {
			return nil
		}
	}
}

func (p *projectFiles) record(path string, data []byte) {
	p.mu.Lock()
	p.sources[path] = data
	p.mu.Unlock()
}

func (p *projectFiles) snapshot() ([]string, [][]byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	names := make([]string, 0, len(p.sources))
	for name := range p.sources {
		names = append(names, name)
	}
	sort.Strings(names)
	sources := make([][]byte, 0, len(names))
	for _, name := range names {
		sources = append(sources, p.sources[name])
	}
	return names, sources
}

var embeddedReact = map[string]string{
	"react":                 "react.mjs",
	"react-dom":             "react-dom-client.mjs",
	"react-dom/client":      "react-dom-client.mjs",
	"react/jsx-runtime":     "jsx-runtime.mjs",
	"react/jsx-dev-runtime": "jsx-dev-runtime.mjs",
}

func isBuiltinCSS(path string) bool {
	return path == "tailwindcss" || strings.HasPrefix(path, "tailwindcss/")
}

type nativeResolution struct{}

func (p *projectFiles) plugin(ctx context.Context, config *projectConfig) api.Plugin {
	return api.Plugin{Name: "blueprint-project", Setup: func(build api.PluginBuild) {
		build.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			if _, skip := args.PluginData.(nativeResolution); skip {
				return api.OnResolveResult{}, nil
			}
			if err := ctx.Err(); err != nil {
				return api.OnResolveResult{}, err
			}
			dir := args.ResolveDir
			if dir == "" {
				dir = p.path
			}
			available, err := p.prepareResolve(dir, args.Path, config)
			if err != nil {
				return api.OnResolveResult{}, err
			}
			if !available {
				if asset, ok := embeddedReact[args.Path]; ok {
					return api.OnResolveResult{Path: asset, Namespace: "blueprint-react"}, nil
				}
				if args.Kind == api.ResolveCSSImportRule && isBuiltinCSS(args.Path) {
					return api.OnResolveResult{Path: args.Path, Namespace: "blueprint-css"}, nil
				}
				return api.OnResolveResult{}, fmt.Errorf("cannot resolve module inside ProjectRoot: %s", args.Path)
			}
			result := build.Resolve(args.Path, api.ResolveOptions{Importer: args.Importer, Namespace: "file", ResolveDir: dir, Kind: args.Kind, PluginData: nativeResolution{}, With: args.With})
			if len(result.Errors) == 0 && !result.External {
				if _, err := p.relative(result.Path); err != nil {
					return api.OnResolveResult{}, err
				}
				real, err := filepath.EvalSymlinks(result.Path)
				if err != nil {
					return api.OnResolveResult{}, err
				}
				if _, err = p.relative(real); err != nil {
					return api.OnResolveResult{}, err
				}
				effects := api.SideEffectsFalse
				if result.SideEffects {
					effects = api.SideEffectsTrue
				}
				return api.OnResolveResult{Path: result.Path, Namespace: "file", Suffix: result.Suffix, SideEffects: effects}, nil
			}
			if asset, ok := embeddedReact[args.Path]; ok {
				return api.OnResolveResult{Path: asset, Namespace: "blueprint-react"}, nil
			}
			if args.Kind == api.ResolveCSSImportRule && isBuiltinCSS(args.Path) {
				return api.OnResolveResult{Path: args.Path, Namespace: "blueprint-css"}, nil
			}
			if result.External {
				if args.Kind == api.ResolveCSSURLToken && (strings.HasPrefix(args.Path, "data:") || strings.HasPrefix(args.Path, "#")) {
					return api.OnResolveResult{Path: args.Path, External: true}, nil
				}
				return api.OnResolveResult{}, fmt.Errorf("external import is not self-contained: %s", args.Path)
			}
			return api.OnResolveResult{Errors: result.Errors, Warnings: result.Warnings}, nil
		})
		build.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "blueprint-css"}, func(api.OnLoadArgs) (api.OnLoadResult, error) {
			contents := ""
			return api.OnLoadResult{Contents: &contents, Loader: api.LoaderCSS}, nil
		})
		build.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "blueprint-react"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			if args.Path == "jsx-dev-runtime.mjs" {
				contents := `export {Fragment, jsx as jsxDEV} from "react/jsx-runtime";`
				return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS, ResolveDir: p.path}, nil
			}
			data, err := blueprint.EmbeddedAssetsFS.ReadFile("assets/vendor/react/" + args.Path)
			if err != nil {
				return api.OnLoadResult{}, err
			}
			contents := string(data)
			if args.Path == "react-dom-client.mjs" {
				contents = `import * as __bpReact from "react";` + strings.ReplaceAll(contents, `N0("react")`, "__bpReact")
			}
			return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS, ResolveDir: p.path}, nil
		})
		build.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "file"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			if err := ctx.Err(); err != nil {
				return api.OnLoadResult{}, err
			}
			data, err := p.read(args.Path)
			if err != nil {
				return api.OnLoadResult{}, err
			}
			if err = p.metadata(args.Path); err != nil {
				return api.OnLoadResult{}, err
			}
			kind := loader(args.Path)
			if kind == api.LoaderNone {
				return api.OnLoadResult{}, fmt.Errorf("unsupported source type: %s", args.Path)
			}
			contents := string(data)
			return api.OnLoadResult{Contents: &contents, Loader: kind, ResolveDir: filepath.Dir(args.Path)}, nil
		})
	}}
}
