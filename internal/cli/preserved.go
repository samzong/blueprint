package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/diagram"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/llmskit"
	"github.com/samzong/blueprint/internal/workspace"
)

func readProjectRegularFile(projectRoot, relSlash string, limit int64) ([]byte, error) {
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.ReadRegularFile(root, filepath.FromSlash(relSlash), limit)
}

func validateManagedEntryPath(projectRoot, entryRel string) (string, error) {
	rel := filepath.FromSlash(entryRel)
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%s: entry must stay inside the project", entryRel)
	}
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return "", err
	}
	defer root.Close()
	parts := strings.Split(filepath.ToSlash(rel), "/")
	cur := ""
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		info, lerr := root.Lstat(cur)
		if lerr != nil {
			if errors.Is(lerr, os.ErrNotExist) && i == len(parts)-1 {
				return filepath.Join(projectRoot, rel), nil
			}
			return "", fmt.Errorf("%s: invalid entry path: %w", entryRel, lerr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%s: entry must not traverse symbolic links", entryRel)
		}
	}
	return filepath.Join(projectRoot, rel), nil
}

func readManagedEntryFile(entryAbs string) ([]byte, bool, error) {
	info, lerr := os.Lstat(entryAbs)
	if lerr != nil {
		if errors.Is(lerr, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, lerr
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, true, fmt.Errorf("%s: entry must be a regular file without symbolic links", filepath.Base(entryAbs))
	}
	root, err := workspace.OpenSafeRoot(filepath.Dir(entryAbs))
	if err != nil {
		return nil, true, err
	}
	defer root.Close()
	data, err := workspace.ReadRegularFile(root, filepath.Base(entryAbs), delivery.MaxStaticAssetBytes)
	if err != nil {
		return nil, true, err
	}
	return data, true, nil
}

func stageManagedProject(ctx context.Context, t *target, dst string) (delivery.SiteOutput, error) {
	if t == nil || t.Project == nil {
		return delivery.SiteOutput{}, fmt.Errorf("managed project required")
	}
	siteRoot, entryRel, entryAbs, err := workspace.ResolveEffectiveSite(t.Project.Root, &t.Project.Manifest)
	if err != nil {
		return delivery.SiteOutput{}, err
	}
	if _, err := validateManagedEntryPath(siteRoot, entryRel); err != nil {
		return delivery.SiteOutput{}, err
	}
	raw, exists, err := readManagedEntryFile(entryAbs)
	if err != nil {
		return delivery.SiteOutput{}, err
	}
	if !exists {
		return delivery.SiteOutput{}, fmt.Errorf("%s: entry file not found", entryAbs)
	}
	if strings.EqualFold(filepath.Ext(entryRel), ".svg") {
		src, err := diagram.CheckFile(ctx, entryAbs)
		if err != nil {
			return delivery.SiteOutput{}, err
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return delivery.SiteOutput{}, err
		}
		outRoot, err := workspace.OpenSafeRoot(dst)
		if err != nil {
			return delivery.SiteOutput{}, err
		}
		defer outRoot.Close()
		if err := workspace.AtomicWrite(outRoot, "index.html", diagram.RenderPreviewHTML(src), 0o644); err != nil {
			return delivery.SiteOutput{}, err
		}
		stagedCompanions, err := stageCompanionFiles(siteRoot, outRoot)
		if err != nil {
			return delivery.SiteOutput{}, err
		}
		return delivery.SiteOutput{RootDir: dst, EntryFile: filepath.Join(dst, "index.html"), SingleFile: !stagedCompanions}, nil
	}
	if _, selfContainedErr := htmlkit.CheckExternalHTML(entryAbs, raw, false); selfContainedErr == nil {
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return delivery.SiteOutput{}, err
		}
		outRoot, err := workspace.OpenSafeRoot(dst)
		if err != nil {
			return delivery.SiteOutput{}, err
		}
		defer outRoot.Close()
		if err := workspace.AtomicWrite(outRoot, "index.html", raw, 0o644); err != nil {
			return delivery.SiteOutput{}, err
		}
		stagedCompanions, err := stageCompanionFiles(siteRoot, outRoot)
		if err != nil {
			return delivery.SiteOutput{}, err
		}
		return delivery.SiteOutput{RootDir: dst, EntryFile: filepath.Join(dst, "index.html"), SingleFile: !stagedCompanions}, nil
	}

	if _, err := htmlkit.CheckExternalHTML(entryAbs, raw, true); err != nil {
		return delivery.SiteOutput{}, err
	}
	if _, err := delivery.StageDirectory(siteRoot, dst); err != nil {
		return delivery.SiteOutput{}, err
	}
	stagedEntry := filepath.Join(dst, filepath.FromSlash(entryRel))
	if _, err := os.Lstat(stagedEntry); err != nil {
		return delivery.SiteOutput{}, fmt.Errorf("%s: entry missing after staging: %w", entryAbs, err)
	}
	if entryRel != "index.html" && path.Dir(entryRel) == "." {
		if _, err := os.Lstat(filepath.Join(dst, "index.html")); errors.Is(err, os.ErrNotExist) {
			outRoot, err := workspace.OpenSafeRoot(dst)
			if err != nil {
				return delivery.SiteOutput{}, err
			}
			defer outRoot.Close()
			if err := workspace.AtomicWrite(outRoot, "index.html", raw, 0o644); err != nil {
				return delivery.SiteOutput{}, err
			}
		}
	}
	return delivery.SiteOutput{RootDir: dst, EntryFile: stagedEntry, SingleFile: false}, nil
}

func stageCompanionFiles(siteRoot string, outRoot *os.Root) (bool, error) {
	ignore, err := delivery.LoadAssetsIgnoreFile(siteRoot)
	if err != nil {
		return false, err
	}
	stagedAny := false
	for _, companion := range []string{"llms.txt", "llms-full.txt"} {
		if ignore != nil && ignore.Match(companion, false) {
			continue
		}
		data, rerr := readProjectRegularFile(siteRoot, companion, delivery.MaxStaticAssetBytes)
		if errors.Is(rerr, os.ErrNotExist) {
			continue
		}
		if rerr != nil {
			return false, rerr
		}
		if err := workspace.AtomicWrite(outRoot, companion, data, 0o644); err != nil {
			return false, err
		}
		stagedAny = true
	}
	return stagedAny, nil
}

func checkManagedHTMLProject(siteRoot, entryAbs string, raw []byte) error {
	if err := htmlkit.CheckDocumentBasics(entryAbs, raw); err != nil {
		return err
	}
	if _, err := htmlkit.CheckExternalHTML(entryAbs, raw, true); err != nil {
		return err
	}
	return checkHTMLCompanions(entryAbs, raw, siteRoot)
}

func checkHTMLCompanions(entryAbs string, raw []byte, siteRoot string) error {
	checked := map[string]bool{}
	for _, href := range llmskit.AlternateMarkdownHrefs(raw) {
		rel, isLocal, err := llmskit.ResolveLocalCompanionPath(href)
		if err != nil {
			return fmt.Errorf("%s: invalid markdown companion link %q: %w", entryAbs, href, err)
		}
		if !isLocal {
			continue
		}
		checked[rel] = true
		data, rerr := readProjectRegularFile(siteRoot, rel, delivery.MaxStaticAssetBytes)
		if rerr != nil {
			return fmt.Errorf("%s: missing or unreadable linked markdown companion %q: %w", entryAbs, href, rerr)
		}
		if verr := llmskit.ValidateCompanion(href, data); verr != nil {
			return fmt.Errorf("%s: %w", entryAbs, verr)
		}
	}
	return checkPresentCompanions(entryAbs, siteRoot, checked)
}

func checkPresentCompanions(entryAbs, siteRoot string, alreadyChecked map[string]bool) error {
	for _, companion := range []string{"llms.txt", "llms-full.txt"} {
		if alreadyChecked[companion] {
			continue
		}
		data, err := readProjectRegularFile(siteRoot, companion, delivery.MaxStaticAssetBytes)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: unreadable %s: %w", entryAbs, companion, err)
		}
		if verr := llmskit.ValidateCompanion(companion, data); verr != nil {
			return fmt.Errorf("%s: %w", entryAbs, verr)
		}
	}
	return nil
}
