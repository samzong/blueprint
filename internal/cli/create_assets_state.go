package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/workspace"
)

type publicThemeState struct {
	assetsExist bool
	themeExists bool
	files       []savedFile
	custom      *savedFile
}

func savePublicThemeState(root *os.Root) (*publicThemeState, error) {
	state := &publicThemeState{}
	assets, err := workspace.OpenDirectory(root, "assets")
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return nil, err
	}
	defer assets.Close()
	state.assetsExist = true
	data, err := workspace.ReadRegularFile(assets, "custom.css", 0)
	if err == nil {
		info, err := assets.Lstat("custom.css")
		if err != nil {
			return nil, err
		}
		state.custom = &savedFile{"custom.css", data, info.Mode().Perm()}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	theme, err := workspace.OpenDirectory(assets, "theme")
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return nil, err
	}
	defer theme.Close()
	state.themeExists = true
	err = fs.WalkDir(theme.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		file := savedFile{name: name, mode: info.Mode()}
		if !entry.IsDir() {
			file.data, err = workspace.ReadRegularFile(theme, filepath.FromSlash(name), 0)
			if err != nil {
				return err
			}
		}
		state.files = append(state.files, file)
		return nil
	})
	return state, err
}

func (s *publicThemeState) restore(root *os.Root) error {
	assets, err := workspace.OpenDirectory(root, "assets")
	if errors.Is(err, fs.ErrNotExist) && !s.assetsExist {
		return nil
	}
	if err != nil {
		return err
	}
	defer assets.Close()
	if err := assets.RemoveAll("theme"); err != nil {
		return err
	}
	if s.themeExists {
		if err := assets.Mkdir("theme", 0755); err != nil {
			return err
		}
		theme, err := workspace.OpenDirectory(assets, "theme")
		if err != nil {
			return err
		}
		defer theme.Close()
		for _, file := range s.files {
			name := filepath.FromSlash(file.name)
			if file.mode.IsDir() {
				err = theme.MkdirAll(name, file.mode.Perm())
			} else {
				parent, openErr := workspace.OpenDirectory(theme, filepath.Dir(name))
				if openErr != nil {
					return openErr
				}
				err = workspace.AtomicWrite(parent, filepath.Base(name), file.data, file.mode.Perm())
				parent.Close()
			}
			if err != nil {
				return err
			}
		}
	}
	if s.custom == nil {
		if err := assets.Remove("custom.css"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else if err := workspace.AtomicWrite(assets, s.custom.name, s.custom.data, s.custom.mode); err != nil {
		return err
	}
	if !s.assetsExist {
		return root.Remove("assets")
	}
	return nil
}
