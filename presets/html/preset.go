package html

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/workspace"
)

type Preset struct{}

func init() { catalog.Register(Preset{}) }

func (Preset) Spec() catalog.PresetSpec {
	return catalog.PresetSpec{ID: catalog.PresetHTML, Delivery: catalog.KindStaticDir, SupportsUserTheme: true, Summary: "Semantic HTML with local assets"}
}

func (p Preset) Create(ctx catalog.BuildContext) (string, error) {
	if err := RunContext(ctx.Context).Err(); err != nil {
		return "", err
	}
	root, err := workspace.OpenSafeRoot(ctx.ProjectRoot)
	if err != nil {
		return "", err
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	root.Close()
	if err != nil {
		return "", err
	}
	if len(entries) > 0 {
		root, err := workspace.OpenSafeRoot(ctx.ProjectRoot)
		if err != nil {
			return "", err
		}
		_, gitErr := root.Lstat(".git")
		root.Close()
		if gitErr == nil {
			return "", fmt.Errorf("refusing to adopt a Git repository root")
		}
		if !os.IsNotExist(gitErr) {
			return "", gitErr
		}
		if err := workspace.AssertSafeSiteDirectory(ctx.ProjectRoot); err != nil {
			return "", err
		}
	} else if err := Scaffold(ctx.ProjectRoot, "html"); err != nil {
		return "", err
	}
	entry, err := filepath.Abs(filepath.Join(ctx.ProjectRoot, "index.html"))
	if err != nil {
		return "", err
	}
	return entry, p.Check(catalog.CheckContext{Context: ctx.Context, ProjectRoot: ctx.ProjectRoot, EntryPath: entry})
}

func (Preset) Check(ctx catalog.CheckContext) error {
	if err := RunContext(ctx.Context).Err(); err != nil {
		return err
	}
	data := ctx.HTML
	entry := ctx.EntryPath
	if entry == "" {
		entry = "index.html"
	}
	if len(data) == 0 {
		name := entry
		if filepath.IsAbs(name) {
			var err error
			name, err = filepath.Rel(ctx.ProjectRoot, name)
			if err != nil {
				return err
			}
		}
		var err error
		data, err = Read(ctx.ProjectRoot, name)
		if err != nil {
			return err
		}
	}
	return CheckContent(entry, data, true)
}

func (p Preset) StageSite(ctx catalog.BuildContext, dst string) (catalog.SiteOutput, error) {
	if err := p.Check(catalog.CheckContext{Context: ctx.Context, ProjectRoot: ctx.ProjectRoot}); err != nil {
		return catalog.SiteOutput{}, err
	}
	source, err := workspace.OpenSafeRoot(ctx.ProjectRoot)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	defer source.Close()
	project, err := filepath.EvalSymlinks(ctx.ProjectRoot)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	destination, err := filepath.Abs(dst)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	target, err := makeDirectory(destination)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	defer target.Close()
	destination, err = filepath.EvalSymlinks(destination)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	if rel, err := filepath.Rel(destination, project); err == nil && (rel == "." || filepath.IsLocal(rel)) {
		return catalog.SiteOutput{}, fmt.Errorf("destination must not contain the project")
	}
	err = fs.WalkDir(source.FS(), ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := RunContext(ctx.Context).Err(); err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || filepath.Join(project, filepath.FromSlash(path)) == destination {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s: symlinks cannot be published", path)
		}
		if d.IsDir() {
			return target.MkdirAll(filepath.FromSlash(path), 0755)
		}
		data, err := workspace.ReadRegularFile(source, filepath.FromSlash(path), 0)
		if err != nil {
			return err
		}
		parent, err := workspace.OpenDirectory(target, filepath.Dir(filepath.FromSlash(path)))
		if err != nil {
			return err
		}
		defer parent.Close()
		return workspace.AtomicWrite(parent, d.Name(), data, 0644)
	})
	return catalog.SiteOutput{RootDir: dst, EntryFile: filepath.Join(dst, "index.html")}, err
}
