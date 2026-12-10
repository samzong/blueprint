package htmlsite

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/llmskit"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
)

type InitResult struct {
	EntryPath string
	Adopted   bool
	Scaffold  bool
}

func Init(ctx context.Context, projectRoot string, theme *themes.ValidatedTheme) (InitResult, error) {
	if err := RunContext(ctx).Err(); err != nil {
		return InitResult{}, err
	}
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return InitResult{}, err
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	root.Close()
	if err != nil {
		return InitResult{}, err
	}
	adopted := false
	scaffolded := false
	if !onlyProjectMetadata(entries) {
		root, err := workspace.OpenSafeRoot(projectRoot)
		if err != nil {
			return InitResult{}, err
		}
		_, gitErr := root.Lstat(".git")
		root.Close()
		if gitErr == nil {
			return InitResult{}, fmt.Errorf("refusing to adopt a Git repository root")
		}
		if !os.IsNotExist(gitErr) {
			return InitResult{}, gitErr
		}
		if err := workspace.AssertSafeSiteDirectory(projectRoot); err != nil {
			return InitResult{}, err
		}
		adopted = true
	} else {
		if err := scaffold(projectRoot, "html", theme); err != nil {
			return InitResult{}, err
		}
		scaffolded = true
	}
	entry, err := filepath.Abs(filepath.Join(projectRoot, "index.html"))
	if err != nil {
		return InitResult{}, err
	}
	if adopted {
		data, err := ReadEntry(projectRoot, entry)
		if err != nil {
			return InitResult{}, err
		}
		if err := CheckContent(entry, data, true); err != nil {
			return InitResult{}, err
		}
		if err := checkPresentCompanionsOnly(entry, filepath.Dir(entry)); err != nil {
			return InitResult{}, err
		}
	} else if err := Check(ctx, projectRoot, entry, nil); err != nil {
		return InitResult{}, err
	}
	return InitResult{EntryPath: entry, Adopted: adopted, Scaffold: scaffolded}, nil
}

func Check(ctx context.Context, projectRoot, entryPath string, htmlBytes []byte) error {
	if err := RunContext(ctx).Err(); err != nil {
		return err
	}
	data := htmlBytes
	entry := entryPath
	if entry == "" {
		entry = "index.html"
	}
	if len(data) == 0 {
		var err error
		data, err = ReadEntry(projectRoot, entry)
		if err != nil {
			return err
		}
	}
	if err := CheckContent(entry, data, true); err != nil {
		return err
	}
	entryDir := projectRoot
	if entryPath != "" {
		resolved := entryPath
		if !filepath.IsAbs(resolved) && projectRoot != "" {
			resolved = filepath.Join(projectRoot, resolved)
		}
		entryDir = filepath.Dir(resolved)
	}
	return checkCompanions(entry, data, entryDir, projectRoot)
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
