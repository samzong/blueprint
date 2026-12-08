package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/workspace"
)

type savedFile struct {
	name string
	data []byte
	mode fs.FileMode
}

type createState struct {
	public         *publicThemeState
	root           *os.Root
	manifest       *savedFile
	theme          []savedFile
	themeExists    bool
	metadataExists bool
}

func saveCreateState(dir string) (*createState, error) {
	root, err := workspace.OpenSafeRoot(dir)
	if err != nil {
		return nil, err
	}
	state := &createState{root: root}
	ok := false
	defer func() {
		if !ok {
			root.Close()
		}
	}()
	state.public, err = savePublicThemeState(root)
	if err != nil {
		return nil, err
	}
	info, err := root.Lstat(".blueprint.json")
	if err == nil {
		raw, err := workspace.ReadRegularFile(root, ".blueprint.json", 0)
		if err != nil {
			return nil, err
		}
		state.manifest = &savedFile{".blueprint.json", raw, info.Mode().Perm()}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	metadata, err := workspace.OpenDirectory(root, ".blueprint")
	if errors.Is(err, fs.ErrNotExist) {
		ok = true
		return state, nil
	}
	if err != nil {
		return nil, err
	}
	defer metadata.Close()
	state.metadataExists = true
	theme, err := workspace.OpenDirectory(metadata, "theme")
	if errors.Is(err, fs.ErrNotExist) {
		ok = true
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
		state.theme = append(state.theme, file)
		return nil
	})
	if err != nil {
		return nil, err
	}
	ok = true
	return state, nil
}

func (s *createState) restore() (resultErr error) {
	defer func() { resultErr = errors.Join(resultErr, s.public.restore(s.root)) }()
	var failures []error
	if s.manifest == nil {
		if err := s.root.Remove(".blueprint.json"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = append(failures, err)
		}
	} else {
		failures = append(failures, workspace.AtomicWrite(s.root, s.manifest.name, s.manifest.data, s.manifest.mode))
	}
	metadata, err := workspace.OpenDirectory(s.root, ".blueprint")
	if errors.Is(err, fs.ErrNotExist) && !s.metadataExists {
		return errors.Join(failures...)
	}
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	defer metadata.Close()
	if err := metadata.RemoveAll("theme"); err != nil {
		return errors.Join(append(failures, err)...)
	}
	if s.themeExists {
		if err := metadata.Mkdir("theme", 0755); err != nil {
			return errors.Join(append(failures, err)...)
		}
		theme, err := workspace.OpenDirectory(metadata, "theme")
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		defer theme.Close()
		for _, file := range s.theme {
			name := filepath.FromSlash(file.name)
			if file.mode.IsDir() {
				err = theme.MkdirAll(name, file.mode.Perm())
			} else {
				parent, openErr := workspace.OpenDirectory(theme, filepath.Dir(name))
				if openErr != nil {
					return errors.Join(append(failures, openErr)...)
				}
				err = workspace.AtomicWrite(parent, filepath.Base(name), file.data, file.mode.Perm())
				parent.Close()
			}
			if err != nil {
				return errors.Join(append(failures, err)...)
			}
		}
	}
	if !s.metadataExists {
		failures = append(failures, s.root.Remove(".blueprint"))
	}
	return errors.Join(failures...)
}

func firstMissingDirectory(dir string) (string, error) {
	missing := ""
	for current := dir; ; current = filepath.Dir(current) {
		if _, err := os.Lstat(current); err == nil {
			return missing, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		missing = current
	}
}
