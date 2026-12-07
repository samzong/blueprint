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
)

func BundleAppDir(ctx context.Context, opts AppBundleOptions) (*BundleResult, error) {
	if opts.OutDir == "" {
		return nil, errors.New("OutDir is required")
	}
	project, err := openProject(opts.ProjectRoot)
	if err != nil {
		return nil, err
	}
	defer project.root.Close()
	destination, err := destinationPath(project, opts.OutDir)
	if err != nil {
		return nil, err
	}
	defer destination.root.Close()
	outDir := destination.path
	if rel, e := filepath.Rel(outDir, project.path); e == nil && (rel == "." || filepath.IsLocal(rel)) {
		return nil, errors.New("OutDir must not contain ProjectRoot")
	}
	out, err := compile(ctx, project.rawPath, opts.EntryPath, nil, opts.Minify)
	if err != nil {
		return nil, err
	}
	shell, err := project.read(filepath.Join(project.path, "index.html"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if len(shell) > 0 {
		out.sources = append(out.sources, shell)
	}
	html, err := appHTML(shell, opts.Title, opts.Lang, out.importMap)
	if err != nil {
		return nil, err
	}
	outputs := map[string][]byte{"index.html": html, "assets/app.js": out.js, "assets/app.css": []byte(combinedCSS(out, opts.ThemeCSS, opts.ExtraCSS))}
	public := opts.PublicDir
	if public == "" {
		public = "public"
	}
	if !filepath.IsAbs(public) {
		public = filepath.Join(project.path, public)
	}
	publicRel, err := project.relative(public)
	if err != nil {
		return nil, err
	}
	public = filepath.Join(project.path, publicRel)
	info, err := project.root.Lstat(publicRel)
	if err == nil {
		if !info.IsDir() {
			return nil, fmt.Errorf("PublicDir must be a directory without symlinks: %s", public)
		}
		if rel, e := filepath.Rel(public, outDir); e == nil && (rel == "." || filepath.IsLocal(rel)) {
			return nil, errors.New("OutDir must not be inside PublicDir")
		}
		err = fs.WalkDir(project.root.FS(), filepath.ToSlash(publicRel), func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("public symlink is not allowed: %s", path)
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("public file must be regular: %s", path)
			}
			rel, err := filepath.Rel(publicRel, filepath.FromSlash(path))
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if _, exists := outputs[rel]; exists {
				return fmt.Errorf("public file collides with bundle output: %s", rel)
			}
			data, err := project.read(filepath.Join(project.path, filepath.FromSlash(path)))
			if err != nil {
				return err
			}
			outputs[rel] = data
			return nil
		})
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = destination.check(); err != nil {
		return nil, err
	}
	if err = destination.root.MkdirAll(destination.relative, 0755); err != nil {
		return nil, err
	}
	target, err := destination.root.OpenRoot(destination.relative)
	if err != nil {
		return nil, err
	}
	defer target.Close()
	names := make([]string, 0, len(outputs))
	for name := range outputs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if err = target.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return nil, err
		}
		if err = replaceOutput(target, name, outputs[name]); err != nil {
			return nil, err
		}
	}
	files := append(out.files, keys(project.sources)...)
	sort.Strings(files)
	files = compactStrings(files)
	return &BundleResult{OutDir: outDir, EntryHTML: filepath.Join(outDir, "index.html"), JSRelPath: "assets/app.js", CSSRelPath: "assets/app.css", SourceFiles: files}, nil
}

func replaceOutput(root *os.Root, name string, data []byte) error {
	info, err := root.Lstat(name)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("output must be a regular file: %s", name)
		}
		if err = root.Remove(name); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	return errors.Join(writeErr, file.Close())
}

func keys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	return out
}

func compactStrings(in []string) []string {
	out := in[:0]
	for _, s := range in {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

type outputDirectory struct {
	path     string
	root     *os.Root
	relative string
}

func (d *outputDirectory) check() error {
	current := "."
	for _, part := range strings.Split(d.relative, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := d.root.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("OutDir components must be directories without symlinks: %s", current)
		}
	}
	return nil
}

func destinationPath(project *projectFiles, path string) (*outputDirectory, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	for ancestor := absolute; ; ancestor = filepath.Dir(ancestor) {
		if real, e := filepath.EvalSymlinks(ancestor); e == nil && real == project.path {
			rel, e := filepath.Rel(ancestor, absolute)
			if e != nil {
				return nil, e
			}
			if rel == "." {
				return nil, errors.New("OutDir must not contain ProjectRoot")
			}
			root, e := project.root.OpenRoot(".")
			if e != nil {
				return nil, e
			}
			destination := &outputDirectory{path: filepath.Join(project.path, rel), root: root, relative: rel}
			if e = destination.check(); e != nil {
				root.Close()
				return nil, e
			}
			return destination, nil
		}
		if filepath.Dir(ancestor) == ancestor {
			break
		}
	}
	current := absolute
	for {
		info, e := os.Lstat(current)
		if e == nil {
			if !info.IsDir() {
				return nil, errors.New("OutDir components must be directories without symlinks")
			}
			real, e := filepath.EvalSymlinks(current)
			if e != nil {
				return nil, e
			}
			root, e := os.OpenRoot(real)
			if e != nil {
				return nil, e
			}
			rel, e := filepath.Rel(current, absolute)
			if e != nil {
				root.Close()
				return nil, e
			}
			return &outputDirectory{path: filepath.Join(real, rel), root: root, relative: rel}, nil
		}
		if !errors.Is(e, fs.ErrNotExist) {
			return nil, e
		}
		parent := filepath.Dir(current)
		if parent == current {
			return nil, e
		}
		current = parent
	}
}
