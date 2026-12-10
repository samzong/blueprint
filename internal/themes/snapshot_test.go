package themes

import (
	"fmt"
	"github.com/samzong/blueprint/internal/workspace"
	"path/filepath"
)

func ApplySnapshot(projectRoot string, theme *ValidatedTheme) (*workspace.ThemeRef, error) {
	if theme == nil {
		return nil, fmt.Errorf("validated theme is required")
	}
	files := make([]ThemeFile, len(theme.Files))
	for i, file := range theme.Files {
		files[i] = ThemeFile{RelativePath: file.RelativePath, Content: append([]byte(nil), file.Content...)}
	}
	validated, err := validateFiles(files, theme.ID, theme.Directory)
	if err != nil {
		return nil, err
	}
	if validated.SHA256 != theme.SHA256 {
		return nil, fmt.Errorf("validated theme content changed")
	}
	parent, err := snapshotParent(projectRoot, true)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	exists, err := existingSnapshot(parent)
	if err != nil {
		return nil, err
	}
	staging := ".theme-tmp-" + workspace.RandomID()
	if err := parent.Mkdir(staging, 0700); err != nil {
		return nil, err
	}
	defer parent.RemoveAll(staging)
	stage, err := workspace.OpenDirectory(parent, staging)
	if err != nil {
		return nil, err
	}
	defer stage.Close()
	for _, file := range files {
		name := filepath.FromSlash(file.RelativePath)
		if err := stage.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return nil, err
		}
		directory, err := workspace.OpenDirectory(stage, filepath.Dir(name))
		if err != nil {
			return nil, err
		}
		writeErr := workspace.AtomicWrite(directory, filepath.Base(name), file.Content, 0644)
		directory.Close()
		if writeErr != nil {
			return nil, writeErr
		}
	}
	backup := ".theme-backup-" + workspace.RandomID()
	if exists {
		if err := parent.Rename("theme", backup); err != nil {
			return nil, err
		}
	}
	if err := parent.Rename(staging, "theme"); err != nil {
		if exists {
			if restoreErr := parent.Rename(backup, "theme"); restoreErr != nil {
				return nil, fmt.Errorf("snapshot replacement failed: %w; previous snapshot remains in %s: %v", err, backup, restoreErr)
			}
		}
		return nil, err
	}
	if exists {
		if err := parent.RemoveAll(backup); err != nil {
			return nil, err
		}
	}
	return &workspace.ThemeRef{ID: validated.ID, SHA256: validated.SHA256, Version: validated.Metadata.Version}, nil
}
