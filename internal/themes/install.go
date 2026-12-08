package themes

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/workspace"
)

func Install(source string, force bool) (*PackageResult, error) {
	info, err := os.Lstat(filepath.Clean(source))
	if err != nil {
		return nil, err
	}
	var theme *ValidatedTheme
	if info.IsDir() {
		theme, err = LoadSourceTheme(source)
	} else {
		if filepath.Ext(source) != ".bptheme" {
			return nil, fmt.Errorf("install requires a source directory or .bptheme file")
		}
		theme, err = readPackage(source)
	}
	if err != nil {
		return nil, err
	}
	config, err := openConfig(true)
	if err != nil {
		return nil, err
	}
	defer config.Close()
	if err := config.Mkdir("themes", 0755); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	store, err := workspace.OpenDirectory(config, "themes")
	if err != nil {
		return nil, err
	}
	defer store.Close()
	lock := ".install-lock-" + theme.ID
	if err := store.Mkdir(lock, 0700); err != nil {
		return nil, fmt.Errorf("theme installation is locked: %w", err)
	}
	defer store.Remove(lock)
	if err := installTarget(store, theme.ID, force); err != nil {
		return nil, err
	}
	staging := ".install-tmp-" + workspace.RandomID()
	if err := store.Mkdir(staging, 0700); err != nil {
		return nil, err
	}
	defer store.RemoveAll(staging)
	stage, err := workspace.OpenDirectory(store, staging)
	if err != nil {
		return nil, err
	}
	defer stage.Close()
	for _, file := range theme.Files {
		name := filepath.FromSlash(file.RelativePath)
		if err := stage.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return nil, err
		}
		parent, err := workspace.OpenDirectory(stage, filepath.Dir(name))
		if err != nil {
			return nil, err
		}
		output, err := parent.OpenFile(filepath.Base(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		parent.Close()
		if err != nil {
			return nil, err
		}
		_, writeErr := output.Write(file.Content)
		if writeErr == nil {
			writeErr = output.Sync()
		}
		if err := errors.Join(writeErr, output.Close()); err != nil {
			return nil, err
		}
	}
	stagedFiles, err := readThemeFiles(stage, ".")
	if err != nil {
		return nil, err
	}
	stagedTheme, err := validateFiles(stagedFiles, theme.ID, stage.Name())
	if err != nil {
		return nil, err
	}
	if stagedTheme.SHA256 != theme.SHA256 {
		return nil, fmt.Errorf("theme paths or content changed on this filesystem")
	}
	if err := stage.Chmod(".", 0755); err != nil {
		return nil, err
	}
	if err := replaceInstallation(store, staging, theme.ID, force); err != nil {
		return nil, err
	}
	return &PackageResult{ID: theme.ID, Version: theme.Metadata.Version, SHA256: theme.SHA256, Directory: filepath.Join(ThemesRootDir(), theme.ID)}, nil
}

func installTarget(store *os.Root, id string, force bool) error {
	info, err := store.Lstat(id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s: installed theme must be a real directory", id)
	}
	if !force {
		return fmt.Errorf("theme %q already exists; use --force to replace it", id)
	}
	return nil
}

func replaceInstallation(store *os.Root, staging, id string, force bool) error {
	if err := installTarget(store, id, force); err != nil {
		return err
	}
	_, err := store.Lstat(id)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	backup := ".install-backup-" + workspace.RandomID()
	if exists {
		if err := store.Rename(id, backup); err != nil {
			return err
		}
	}
	if err := store.Rename(staging, id); err != nil {
		if exists {
			if restoreErr := store.Rename(backup, id); restoreErr != nil {
				return fmt.Errorf("installation failed: %w; previous theme remains in %s: %v", err, backup, restoreErr)
			}
		}
		return err
	}
	if exists {
		return store.RemoveAll(backup)
	}
	return nil
}
