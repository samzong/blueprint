package themes

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samzong/blueprint/internal/workspace"
)

func assetDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func ExportedAssets(theme *ValidatedTheme) map[string]string {
	assets := map[string]string{}
	for _, file := range theme.Files {
		if strings.HasPrefix(file.RelativePath, "assets/") {
			assets["assets/theme/"+strings.TrimPrefix(file.RelativePath, "assets/")] = assetDigest(file.Content)
		}
	}
	return assets
}

func CheckManagedAssets(project string, ref *workspace.ThemeRef) error {
	if err := workspace.ValidateThemeRef(ref); err != nil {
		return err
	}
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return err
	}
	defer root.Close()
	expected := map[string]string{}
	if ref != nil {
		expected = ref.Assets
	}
	conflicts := map[string]bool{}
	for name, digest := range expected {
		data, err := workspace.ReadRegularFile(root, filepath.FromSlash(name), 0)
		if err != nil || assetDigest(data) != digest {
			conflicts[name] = true
		}
	}
	assets, err := workspace.OpenDirectory(root, "assets/theme")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		conflicts["assets/theme"] = true
	} else if err == nil {
		defer assets.Close()
		walkErr := fs.WalkDir(assets.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
			key := "assets/theme/" + name
			if walkErr != nil {
				conflicts[key] = true
				return nil
			}
			if name == "." || entry.IsDir() {
				return nil
			}
			if _, exists := expected[key]; !exists || !entry.Type().IsRegular() {
				conflicts[key] = true
			}
			return nil
		})
		if walkErr != nil {
			return walkErr
		}
	}
	if len(conflicts) > 0 {
		names := make([]string, 0, len(conflicts))
		for name := range conflicts {
			names = append(names, name)
		}
		sort.Strings(names)
		return fmt.Errorf("managed theme asset conflicts:\n%s", strings.Join(names, "\n"))
	}
	return nil
}

type treeReplacement struct {
	remove   bool
	parent   *os.Root
	target   string
	stage    string
	backup   string
	replaced bool
	existed  bool
}

func stageTree(parent *os.Root, target string, files []ThemeFile) (*treeReplacement, error) {
	tree := &treeReplacement{remove: len(files) == 0, parent: parent, target: target, stage: ".theme-tmp-" + workspace.RandomID(), backup: ".theme-backup-" + workspace.RandomID()}
	if _, err := parent.Lstat(target); err == nil {
		old, err := workspace.OpenDirectory(parent, target)
		if err != nil {
			return nil, err
		}
		old.Close()
		tree.existed = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := parent.Mkdir(tree.stage, 0700); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = parent.RemoveAll(tree.stage)
		}
	}()
	stage, err := workspace.OpenDirectory(parent, tree.stage)
	if err != nil {
		return nil, err
	}
	defer stage.Close()
	for _, file := range files {
		if !safeThemeFile(file.RelativePath) {
			return nil, fmt.Errorf("invalid theme file path")
		}
		name := filepath.FromSlash(file.RelativePath)
		if err := stage.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return nil, err
		}
		dir, err := workspace.OpenDirectory(stage, filepath.Dir(name))
		if err != nil {
			return nil, err
		}
		writeErr := workspace.AtomicWrite(dir, filepath.Base(name), file.Content, 0644)
		dir.Close()
		if writeErr != nil {
			return nil, writeErr
		}
	}
	if err := stage.Chmod(".", 0755); err != nil {
		return nil, err
	}
	ok = true
	return tree, nil
}

func (tree *treeReplacement) replace() error {
	if tree.existed {
		if err := tree.parent.Rename(tree.target, tree.backup); err != nil {
			return err
		}
	}
	if tree.remove {
		tree.replaced = true
		return nil
	}
	if err := tree.parent.Rename(tree.stage, tree.target); err != nil {
		if tree.existed {
			return errors.Join(err, tree.parent.Rename(tree.backup, tree.target))
		}
		return err
	}
	tree.replaced = true
	return nil
}

func (tree *treeReplacement) finish(commit bool) error {
	defer tree.parent.Close()
	var err error
	if tree.replaced && !commit {
		err = tree.parent.RemoveAll(tree.target)
		if err == nil && tree.existed {
			err = tree.parent.Rename(tree.backup, tree.target)
		}
	}
	if commit {
		err = tree.parent.RemoveAll(tree.backup)
	}
	return errors.Join(err, tree.parent.RemoveAll(tree.stage))
}

func ExportAssets(project string, theme *ValidatedTheme) (map[string]string, error) {
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll("assets", 0755); err != nil {
		return nil, err
	}
	parent, err := workspace.OpenDirectory(root, "assets")
	if err != nil {
		return nil, err
	}
	tree, err := stageTree(parent, "theme", publicAssetFiles(theme))
	if err != nil {
		parent.Close()
		return nil, err
	}
	if err := tree.replace(); err != nil {
		return nil, errors.Join(err, tree.finish(false))
	}
	return ExportedAssets(theme), tree.finish(true)
}

func publicAssetFiles(theme *ValidatedTheme) []ThemeFile {
	var files []ThemeFile
	for _, file := range theme.Files {
		if strings.HasPrefix(file.RelativePath, "assets/") {
			files = append(files, ThemeFile{RelativePath: strings.TrimPrefix(file.RelativePath, "assets/"), Content: file.Content})
		}
	}
	return files
}

func Sync(project string) (*workspace.ThemeRef, error) {
	return SyncIn("", project)
}

func SyncIn(workingDir, project string) (result *workspace.ThemeRef, resultErr error) {
	manifest, err := workspace.ReadManifest(project)
	if err != nil {
		return nil, err
	}
	if manifest.Deployment != nil && manifest.Deployment.Credentials != nil {
		return nil, fmt.Errorf("legacy deployment credentials must be migrated before updating the project (run \"blueprint deploy\")")
	}
	if manifest.Theme == nil {
		return nil, fmt.Errorf("theme sync requires a project with a Theme")
	}
	if strings.EqualFold(filepath.Ext(manifest.Entry), ".svg") {
		return nil, fmt.Errorf("SVG diagram Artifacts do not use Themes")
	}
	legacy, exists, err := legacySnapshot(project, manifest.Theme)
	if err != nil {
		return nil, err
	}
	baseline := *manifest.Theme
	if exists && len(baseline.Assets) == 0 {
		if _, err := os.Lstat(filepath.Join(project, "assets", "theme")); err == nil {
			baseline.Assets = ExportedAssets(legacy)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	if err := CheckManagedAssets(project, &baseline); err != nil {
		return nil, err
	}
	theme, ref, err := ResolveProjectTheme(workingDir, project, manifest.Theme)
	if err != nil {
		return nil, err
	}
	var trees []*treeReplacement
	commit := false
	defer func() {
		for i := len(trees) - 1; i >= 0; i-- {
			resultErr = errors.Join(resultErr, trees[i].finish(commit))
		}
		if commit && resultErr == nil {
			resultErr = pruneThemeMetadata(project)
		}
	}()
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll("assets", 0755); err != nil {
		return nil, err
	}
	assets, err := workspace.OpenDirectory(root, "assets")
	if err != nil {
		return nil, err
	}
	export, err := stageTree(assets, "theme", publicAssetFiles(theme))
	if err != nil {
		assets.Close()
		return nil, err
	}
	trees = append(trees, export)
	if exists {
		parent, err := snapshotParent(project, false)
		if err != nil {
			return nil, err
		}
		removal, err := stageTree(parent, "theme", nil)
		if err != nil {
			parent.Close()
			return nil, err
		}
		trees = append(trees, removal)
	}
	for _, tree := range trees {
		if err := tree.replace(); err != nil {
			return nil, err
		}
	}
	manifest.Theme = ref
	if err := workspace.WriteManifest(project, manifest); err != nil {
		return nil, err
	}
	commit = true
	return ref, nil
}

func legacySnapshot(project string, ref *workspace.ThemeRef) (*ValidatedTheme, bool, error) {
	parent, err := snapshotParent(project, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	_, err = parent.Lstat("theme")
	parent.Close()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	theme, err := LoadSnapshot(project, ref)
	if err != nil {
		return nil, true, fmt.Errorf("%w. Back up the legacy snapshot at %q before resolving this conflict. Then rerun blueprint theme sync %q.", err, filepath.Join(project, ".blueprint", "theme"), project)
	}
	return theme, true, nil
}

func pruneThemeMetadata(project string) error {
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return err
	}
	defer root.Close()
	metadata, err := workspace.OpenDirectory(root, ".blueprint")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	entries, err := fs.ReadDir(metadata.FS(), ".")
	metadata.Close()
	if err != nil || len(entries) != 0 {
		return err
	}
	return root.Remove(".blueprint")
}
