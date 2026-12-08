package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/workspace"
)

func isPre04CreatedWith(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if trimmed[0] == 'v' || trimmed[0] == 'V' {
		trimmed = trimmed[1:]
	}
	if idx := strings.IndexAny(trimmed, "-+"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	parts := strings.Split(trimmed, ".")
	if len(parts) < 2 {
		return false
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil || major != 0 {
		return false
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil {
		return false
	}
	return minor >= 0 && minor < 4
}

func readProjectRegularFile(projectRoot, relSlash string, limit int64) ([]byte, error) {
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.ReadRegularFile(root, filepath.FromSlash(relSlash), limit)
}

func inspectPreservedEntry(t *target) ([]byte, bool, error) {
	if t == nil || t.Project == nil || t.Preset == nil || t.Project.Manifest.Preset == catalog.PresetHTML {
		return nil, false, nil
	}
	raw, err := readProjectRegularFile(t.Project.Root, t.Project.Manifest.Entry, delivery.MaxStaticAssetBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	stamp := htmlkit.InspectBuildStamp(raw)
	if stamp.Present && stamp.Intact && stamp.Preset == string(t.Project.Manifest.Preset) {
		return raw, false, nil
	}
	return raw, true, nil
}

func stagePreservedProject(t *target, raw []byte, dst string) (catalog.SiteOutput, error) {
	allowLocal := t.Preset.Spec().Delivery == catalog.KindStaticDir
	if _, err := htmlkit.CheckExternalHTML(t.Entry, raw, allowLocal); err != nil {
		return catalog.SiteOutput{}, err
	}
	if !allowLocal {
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
		return catalog.SiteOutput{RootDir: dst, EntryFile: filepath.Join(dst, "index.html"), SingleFile: true}, nil
	}
	if err := stagePreservedDirectory(t.Project.Root, dst); err != nil {
		return catalog.SiteOutput{}, err
	}
	entryRel := filepath.FromSlash(t.Project.Manifest.Entry)
	stagedEntry := filepath.Join(dst, entryRel)
	if _, err := os.Lstat(stagedEntry); err != nil {
		return catalog.SiteOutput{}, fmt.Errorf("%s: preserved entry missing after staging: %w", t.Entry, err)
	}
	if entryRel != "index.html" && filepath.Dir(entryRel) == "." {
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

func stagePreservedDirectory(srcDir, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	targetInfo, err := os.Stat(dstDir)
	if err != nil {
		return err
	}
	source, err := workspace.OpenSafeRoot(srcDir)
	if err != nil {
		return err
	}
	defer source.Close()
	return fs.WalkDir(source.FS(), ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if rel == "." {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" || rel == "src" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s: symbolic links are not publishable site assets", rel)
		}
		localRel := filepath.FromSlash(rel)
		dstPath := filepath.Join(dstDir, localRel)
		if d.IsDir() {
			dirInfo, err := d.Info()
			if err != nil {
				return err
			}
			if os.SameFile(dirInfo, targetInfo) {
				return fs.SkipDir
			}
			return os.MkdirAll(dstPath, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: unsupported file type in site assets", rel)
		}
		data, err := workspace.ReadRegularFile(source, localRel, delivery.MaxStaticAssetBytes)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dstPath, data, 0o644)
	})
}

func checkLegacyPreservedProject(t *target, raw []byte) error {
	if err := htmlkit.CheckDocumentBasics(t.Entry, raw); err != nil {
		return err
	}
	allowLocal := t.Preset.Spec().Delivery == catalog.KindStaticDir
	if _, err := htmlkit.CheckExternalHTML(t.Entry, raw, allowLocal); err != nil {
		return err
	}
	if t.Project.Manifest.Preset == catalog.PresetArchive {
		entryDir := path.Dir(t.Project.Manifest.Entry)
		for _, companion := range []string{"llms.txt", "llms-full.txt"} {
			rel := companion
			if entryDir != "." && entryDir != "" {
				rel = path.Join(entryDir, companion)
			}
			data, err := readProjectRegularFile(t.Project.Root, rel, delivery.MaxStaticAssetBytes)
			if err != nil {
				return fmt.Errorf("%s: missing or unreadable %s: %w", t.Entry, companion, err)
			}
			if len(bytes.TrimSpace(data)) == 0 {
				return fmt.Errorf("%s: %s must not be empty", t.Entry, companion)
			}
		}
	}
	return nil
}

func guardProjectCompiledEntry(projectRoot, relSlash string, preset catalog.PresetID) error {
	raw, err := readProjectRegularFile(projectRoot, relSlash, delivery.MaxStaticAssetBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	stamp := htmlkit.InspectBuildStamp(raw)
	if stamp.Present && stamp.Intact && stamp.Preset == string(preset) {
		return nil
	}
	return fmt.Errorf("refusing to overwrite existing %s (not an unmodified %s compiler output); preview or deploy it directly, write to an external --output <file>, or pass --force to overwrite", path.Base(filepath.ToSlash(relSlash)), preset)
}

func guardExistingCompiledOutput(targetEntry string, preset catalog.PresetID) error {
	info, err := os.Lstat(targetEntry)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("%s: output must be a regular file without symbolic links", filepath.Base(targetEntry))
	}
	root, err := workspace.OpenSafeRoot(filepath.Dir(targetEntry))
	if err != nil {
		return err
	}
	defer root.Close()
	raw, err := workspace.ReadRegularFile(root, filepath.Base(targetEntry), delivery.MaxStaticAssetBytes)
	if err != nil {
		return err
	}
	stamp := htmlkit.InspectBuildStamp(raw)
	if stamp.Present && stamp.Intact && stamp.Preset == string(preset) {
		return nil
	}
	return fmt.Errorf("refusing to overwrite existing %s (not an unmodified %s compiler output); preview or deploy it directly, write to an external --output <file>, or pass --force to overwrite", filepath.Base(targetEntry), preset)
}
