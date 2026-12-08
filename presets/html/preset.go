package html

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/workspace"
)

type Handler struct{}

func init() { catalog.Register(Handler{}) }

func (Handler) Spec() catalog.KindSpec {
	return catalog.KindSpec{
		ID:         catalog.KindPage,
		Compilable: false,
		Summary:    "Standalone HTML page with local assets",
	}
}

func (h Handler) Init(ctx catalog.BuildContext) (catalog.InitResult, error) {
	if err := RunContext(ctx.Context).Err(); err != nil {
		return catalog.InitResult{}, err
	}
	root, err := workspace.OpenSafeRoot(ctx.ProjectRoot)
	if err != nil {
		return catalog.InitResult{}, err
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	root.Close()
	if err != nil {
		return catalog.InitResult{}, err
	}
	adopted := false
	scaffolded := false
	if !onlyProjectMetadata(entries) {
		root, err := workspace.OpenSafeRoot(ctx.ProjectRoot)
		if err != nil {
			return catalog.InitResult{}, err
		}
		_, gitErr := root.Lstat(".git")
		root.Close()
		if gitErr == nil {
			return catalog.InitResult{}, fmt.Errorf("refusing to adopt a Git repository root")
		}
		if !os.IsNotExist(gitErr) {
			return catalog.InitResult{}, gitErr
		}
		if err := workspace.AssertSafeSiteDirectory(ctx.ProjectRoot); err != nil {
			return catalog.InitResult{}, err
		}
		adopted = true
	} else {
		if err := scaffold(ctx.ProjectRoot, "html", ctx.ThemeID); err != nil {
			return catalog.InitResult{}, err
		}
		scaffolded = true
	}
	entry, err := filepath.Abs(filepath.Join(ctx.ProjectRoot, "index.html"))
	if err != nil {
		return catalog.InitResult{}, err
	}
	if err := h.Check(catalog.CheckContext{Context: ctx.Context, ProjectRoot: ctx.ProjectRoot, EntryPath: entry}); err != nil {
		return catalog.InitResult{}, err
	}
	return catalog.InitResult{EntryPath: entry, Adopted: adopted, Scaffold: scaffolded}, nil
}

func (Handler) Build(ctx catalog.BuildContext) (string, error) {
	return "", fmt.Errorf("page projects have no build step; edit index.html directly")
}

func (Handler) Check(ctx catalog.CheckContext) error {
	if err := RunContext(ctx.Context).Err(); err != nil {
		return err
	}
	data := ctx.HTML
	entry := ctx.EntryPath
	if entry == "" {
		entry = "index.html"
	}
	if len(data) == 0 {
		var err error
		data, err = ReadEntry(ctx.ProjectRoot, entry)
		if err != nil {
			return err
		}
	}
	return CheckContent(entry, data, true)
}

func (Handler) SourceHash(projectRoot string) (string, error) {
	return "", nil
}
