package html

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/llmskit"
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
	if adopted {
		data, err := ReadEntry(ctx.ProjectRoot, entry)
		if err != nil {
			return catalog.InitResult{}, err
		}
		if err := CheckContent(entry, data, true); err != nil {
			return catalog.InitResult{}, err
		}
		if err := checkPresentCompanionsOnly(entry, filepath.Dir(entry)); err != nil {
			return catalog.InitResult{}, err
		}
	} else if err := h.Check(catalog.CheckContext{Context: ctx.Context, ProjectRoot: ctx.ProjectRoot, EntryPath: entry}); err != nil {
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
	if err := CheckContent(entry, data, true); err != nil {
		return err
	}
	entryDir := ctx.ProjectRoot
	if ctx.EntryPath != "" {
		resolved := ctx.EntryPath
		if !filepath.IsAbs(resolved) && ctx.ProjectRoot != "" {
			resolved = filepath.Join(ctx.ProjectRoot, resolved)
		}
		entryDir = filepath.Dir(resolved)
	}
	return checkCompanions(entry, data, entryDir, ctx.ProjectRoot)
}

func checkCompanions(entry string, htmlBytes []byte, entryDir, projectRoot string) error {
	checked := map[string]bool{}
	for _, href := range llmskit.AlternateMarkdownHrefs(htmlBytes) {
		rel, isLocal, err := llmskit.ResolveLocalCompanionPath(href)
		if err != nil {
			return fmt.Errorf("%s: invalid markdown companion link %q: %w", entry, href, err)
		}
		if !isLocal {
			continue
		}
		checked[rel] = true
		data, rerr := readCompanionWithFallback(entryDir, projectRoot, rel)
		if rerr != nil {
			return fmt.Errorf("%s: missing or unreadable linked markdown companion %q: %w", entry, href, rerr)
		}
		if verr := llmskit.ValidateCompanion(href, data); verr != nil {
			return fmt.Errorf("%s: %w", entry, verr)
		}
	}
	return checkPresentCompanionsWithSkip(entry, entryDir, checked)
}

func checkPresentCompanionsOnly(entry, entryDir string) error {
	return checkPresentCompanionsWithSkip(entry, entryDir, nil)
}

func checkPresentCompanionsWithSkip(entry, entryDir string, checked map[string]bool) error {
	if entryDir == "" {
		return nil
	}
	for _, companion := range []string{"llms.txt", "llms-full.txt"} {
		if checked[companion] {
			continue
		}
		data, err := readRegularCompanion(entryDir, companion)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: unreadable %s: %w", entry, companion, err)
		}
		if verr := llmskit.ValidateCompanion(companion, data); verr != nil {
			return fmt.Errorf("%s: %w", entry, verr)
		}
	}
	return nil
}

func readCompanionWithFallback(entryDir, projectRoot, rel string) ([]byte, error) {
	if entryDir != "" {
		data, err := readRegularCompanion(entryDir, rel)
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			return data, err
		}
	}
	if projectRoot != "" && projectRoot != entryDir {
		return readRegularCompanion(projectRoot, rel)
	}
	return nil, os.ErrNotExist
}

func readRegularCompanion(dir, rel string) ([]byte, error) {
	root, err := workspace.OpenSafeRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.ReadRegularFile(root, filepath.FromSlash(rel), 0)
}

func (Handler) SourceHash(projectRoot string) (string, error) {
	return "", nil
}
