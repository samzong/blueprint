package themes

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/samzong/blueprint/internal/workspace"
)

func snapshotParent(projectRoot string, create bool) (*os.Root, error) {
	root, err := workspace.OpenSafeRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if create {
		if err := root.Mkdir(".blueprint", 0755); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	return workspace.OpenDirectory(root, ".blueprint")
}

func existingSnapshot(parent *os.Root) (bool, error) {
	root, err := workspace.OpenDirectory(parent, "theme")
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer root.Close()
	_, err = readThemeFiles(root, ".")
	return true, err
}

func RemoveSnapshot(projectRoot string) error {
	parent, err := snapshotParent(projectRoot, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer parent.Close()
	exists, err := existingSnapshot(parent)
	if err != nil || !exists {
		return err
	}
	return parent.RemoveAll("theme")
}

func VerifySnapshot(projectRoot string, ref *workspace.ThemeRef) error {
	_, err := LoadSnapshot(projectRoot, ref)
	return err
}

func LoadSnapshot(projectRoot string, ref *workspace.ThemeRef) (*ValidatedTheme, error) {
	if err := workspace.ValidateThemeRef(ref); err != nil {
		return nil, err
	}
	parent, err := snapshotParent(projectRoot, false)
	if errors.Is(err, fs.ErrNotExist) && ref == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	root, err := workspace.OpenDirectory(parent, "theme")
	if errors.Is(err, fs.ErrNotExist) && ref == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if ref == nil {
		return nil, fmt.Errorf("unexpected theme snapshot without recorded theme metadata")
	}
	files, err := readThemeFiles(root, ".")
	if err != nil {
		return nil, err
	}
	validated, err := validateFiles(files, ref.ID, root.Name())
	if err != nil {
		return nil, err
	}
	if validated.SHA256 != ref.SHA256 {
		return nil, fmt.Errorf("theme snapshot digest mismatch")
	}
	return validated, nil
}
