package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/diagram"
	"github.com/samzong/blueprint/internal/htmlkit"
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

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func inspectEntryOwnership(entryAbs string, kind catalog.Kind) (raw []byte, exists bool, owned bool, stamp htmlkit.StampInfo, err error) {
	info, lerr := os.Lstat(entryAbs)
	if lerr != nil {
		if errors.Is(lerr, os.ErrNotExist) {
			return nil, false, true, htmlkit.StampInfo{}, nil
		}
		return nil, false, false, htmlkit.StampInfo{}, lerr
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, true, false, htmlkit.StampInfo{}, fmt.Errorf("%s: entry must be a regular file without symbolic links", filepath.Base(entryAbs))
	}
	root, err := workspace.OpenSafeRoot(filepath.Dir(entryAbs))
	if err != nil {
		return nil, true, false, htmlkit.StampInfo{}, err
	}
	defer root.Close()
	data, err := workspace.ReadRegularFile(root, filepath.Base(entryAbs), delivery.MaxStaticAssetBytes)
	if err != nil {
		return nil, true, false, htmlkit.StampInfo{}, err
	}
	infoStamp := htmlkit.InspectBuildStamp(data)
	isOwned := infoStamp.Present && infoStamp.Intact && catalog.MatchesStampKind(infoStamp.Preset, kind)
	return data, true, isOwned, infoStamp, nil
}

func guardOwnedBuildOutput(outputPath string, kind catalog.Kind) error {
	raw, exists, owned, _, err := inspectEntryOwnership(outputPath, kind)
	if err != nil {
		return err
	}
	if exists && !owned {
		return fmt.Errorf("refusing to overwrite existing %s (not an unmodified %s build output); remove it or write to another --output path", filepath.Base(outputPath), kind)
	}
	if kind != catalog.KindDocs {
		return nil
	}
	outDir := filepath.Dir(outputPath)
	expectedOutputs := map[string]string(nil)
	if exists {
		expectedOutputs = htmlkit.InspectOutputsMeta(raw)
	}
	for _, companion := range []string{"llms.txt", "llms-full.txt"} {
		companionPath := filepath.Join(outDir, companion)
		info, lerr := os.Lstat(companionPath)
		if errors.Is(lerr, os.ErrNotExist) {
			continue
		}
		if lerr != nil {
			return lerr
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to overwrite non-regular %s", companion)
		}
		if !exists {
			return fmt.Errorf("refusing to overwrite existing %s without an owned %s index.html", companion, kind)
		}
		expectedHash, recorded := expectedOutputs[companion]
		if !recorded {
			return fmt.Errorf("refusing to overwrite existing %s (not recorded in %s outputs); remove it before running blueprint build", companion, filepath.Base(outputPath))
		}
		data, rerr := readProjectRegularFile(outDir, companion, delivery.MaxStaticAssetBytes)
		if rerr != nil {
			return rerr
		}
		if sha256Hex(data) != expectedHash {
			return fmt.Errorf("refusing to overwrite modified %s; remove it before running blueprint build", companion)
		}
	}
	return nil
}

func stageManagedProject(ctx context.Context, t *target, dst string, requireFresh bool) (catalog.SiteOutput, error) {
	if t == nil || t.Project == nil {
		return catalog.SiteOutput{}, fmt.Errorf("managed project required")
	}
	siteRoot, entryRel, entryAbs, err := workspace.ResolveEffectiveSite(t.Project.Root, &t.Project.Manifest)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	if _, err := validateManagedEntryPath(siteRoot, entryRel); err != nil {
		return catalog.SiteOutput{}, err
	}
	raw, exists, owned, stamp, err := inspectEntryOwnership(entryAbs, t.Project.Manifest.Kind)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	if !exists {
		if t.Handler != nil && t.Handler.Spec().Compilable {
			return catalog.SiteOutput{}, fmt.Errorf("not built: %s does not exist; run \"blueprint build\" first", entryRel)
		}
		return catalog.SiteOutput{}, fmt.Errorf("%s: entry file not found", entryAbs)
	}
	if strings.EqualFold(filepath.Ext(entryRel), ".svg") {
		src, err := diagram.CheckFile(ctx, entryAbs)
		if err != nil {
			return catalog.SiteOutput{}, err
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return catalog.SiteOutput{}, err
		}
		outRoot, err := workspace.OpenSafeRoot(dst)
		if err != nil {
			return catalog.SiteOutput{}, err
		}
		defer outRoot.Close()
		if err := workspace.AtomicWrite(outRoot, "index.html", diagram.RenderPreviewHTML(src), 0o644); err != nil {
			return catalog.SiteOutput{}, err
		}
		return catalog.SiteOutput{RootDir: dst, EntryFile: filepath.Join(dst, "index.html"), SingleFile: true}, nil
	}
	if requireFresh && owned && t.Handler != nil && t.Handler.Spec().Compilable {
		currentHash, hashErr := t.Handler.SourceHash(t.Project.Root)
		if hashErr == nil && currentHash != "" && stamp.SourceHash != currentHash {
			return catalog.SiteOutput{}, fmt.Errorf("stale build: src/ changed since %s was built; run \"blueprint build\" before deploying", entryRel)
		}
	}
	if _, selfContainedErr := htmlkit.CheckExternalHTML(entryAbs, raw, false); selfContainedErr == nil {
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return catalog.SiteOutput{}, err
		}
		outRoot, err := workspace.OpenSafeRoot(dst)
		if err != nil {
			return catalog.SiteOutput{}, err
		}
		defer outRoot.Close()
		if err := workspace.AtomicWrite(outRoot, "index.html", raw, 0o644); err != nil {
			return catalog.SiteOutput{}, err
		}
		singleFile := true
		if t.Project.Manifest.Kind == catalog.KindDocs {
			ignore, err := delivery.LoadAssetsIgnoreFile(siteRoot)
			if err != nil {
				return catalog.SiteOutput{}, err
			}
			for _, companion := range []string{"llms.txt", "llms-full.txt"} {
				if ignore != nil && ignore.Match(companion, false) {
					continue
				}
				data, rerr := readProjectRegularFile(siteRoot, companion, delivery.MaxStaticAssetBytes)
				if errors.Is(rerr, os.ErrNotExist) {
					continue
				}
				if rerr != nil {
					return catalog.SiteOutput{}, rerr
				}
				if err := workspace.AtomicWrite(outRoot, companion, data, 0o644); err != nil {
					return catalog.SiteOutput{}, err
				}
				singleFile = false
			}
		}
		return catalog.SiteOutput{RootDir: dst, EntryFile: filepath.Join(dst, "index.html"), SingleFile: singleFile}, nil
	}

	localRefs, err := htmlkit.CheckExternalHTML(entryAbs, raw, true)
	if err != nil {
		return catalog.SiteOutput{}, err
	}
	skipTop := map[string]bool{}
	if siteRoot == t.Project.Root && !referencesSrcDir(localRefs) {
		skipTop["src"] = true
	}
	if _, err := delivery.StageDirectoryWithOptions(siteRoot, dst, delivery.StageDirectoryOptions{SkipTopLevel: skipTop}); err != nil {
		return catalog.SiteOutput{}, err
	}
	stagedEntry := filepath.Join(dst, filepath.FromSlash(entryRel))
	if _, err := os.Lstat(stagedEntry); err != nil {
		return catalog.SiteOutput{}, fmt.Errorf("%s: entry missing after staging: %w", entryAbs, err)
	}
	if entryRel != "index.html" && path.Dir(entryRel) == "." {
		if _, err := os.Lstat(filepath.Join(dst, "index.html")); errors.Is(err, os.ErrNotExist) {
			outRoot, err := workspace.OpenSafeRoot(dst)
			if err != nil {
				return catalog.SiteOutput{}, err
			}
			defer outRoot.Close()
			if err := workspace.AtomicWrite(outRoot, "index.html", raw, 0o644); err != nil {
				return catalog.SiteOutput{}, err
			}
		}
	}
	return catalog.SiteOutput{RootDir: dst, EntryFile: stagedEntry, SingleFile: false}, nil
}

func referencesSrcDir(refs []string) bool {
	for _, ref := range refs {
		cleaned := strings.TrimPrefix(path.Clean(strings.TrimPrefix(ref, "./")), "/")
		if cleaned == "src" || strings.HasPrefix(cleaned, "src/") {
			return true
		}
	}
	return false
}

func checkPreservedProject(t *target, siteRoot, entryAbs string, raw []byte) error {
	if err := htmlkit.CheckDocumentBasics(entryAbs, raw); err != nil {
		return err
	}
	if _, err := htmlkit.CheckExternalHTML(entryAbs, raw, true); err != nil {
		return err
	}
	if t.Project.Manifest.Kind == catalog.KindDocs {
		for _, companion := range []string{"llms.txt", "llms-full.txt"} {
			data, err := readProjectRegularFile(siteRoot, companion, delivery.MaxStaticAssetBytes)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return fmt.Errorf("%s: unreadable %s: %w", entryAbs, companion, err)
			}
			if len(bytes.TrimSpace(data)) == 0 {
				return fmt.Errorf("%s: %s must not be empty", entryAbs, companion)
			}
		}
	}
	return nil
}
