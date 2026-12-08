package themes

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/workspace"
)

func Init(directory string, kind catalog.Kind, mode ThemeMode) (*ValidatedTheme, error) {
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	id := filepath.Base(absolute)
	if err := AssertValidThemeID(id); err != nil {
		return nil, err
	}
	if kind != "" && !catalog.IsValidKind(string(kind)) {
		return nil, fmt.Errorf("kind must be page, slides, or docs")
	}
	if mode != "light" && mode != "dark" && mode != "both" {
		return nil, fmt.Errorf("mode must be light, dark, or both")
	}
	metadata := ThemeMetadata{ID: id, Version: "0.1.0", Description: "A reusable visual system.", Kind: kind, Mode: mode, Palettes: map[string]ModePalette{}}
	for _, item := range []struct{ mode, bg, fg, accent string }{{"light", "#ffffff", "#111111", "#003399"}, {"dark", "#111111", "#ffffff", "#99ccff"}} {
		if mode == "both" || string(mode) == item.mode {
			metadata.Palettes[item.mode] = ModePalette{Surfaces: map[string]string{"bg": item.bg}, Text: map[string]string{"fg": item.fg}, Marks: map[string]string{"accent": item.accent}}
		}
	}
	data, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return nil, err
	}
	files := []ThemeFile{
		{RelativePath: "THEME.md", Content: []byte("# " + id + "\n\nUse clear typography, readable contrast, and consistent spacing.\n")},
		{RelativePath: "theme.json", Content: append(data, '\n')},
		{RelativePath: "assets/theme.css", Content: []byte("@layer theme {\n" + PaletteTokenCSS(metadata.Palettes) + "\n}\n")},
	}
	theme, err := validateFiles(files, id, absolute)
	if err != nil {
		return nil, err
	}
	created := false
	if err := os.MkdirAll(filepath.Dir(absolute), 0755); err != nil {
		return nil, err
	}
	if err := os.Mkdir(absolute, 0755); err == nil {
		created = true
	} else if !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	root, err := workspace.OpenSafeRoot(absolute)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	if len(entries) != 0 {
		return nil, fmt.Errorf("%s: theme init requires an empty directory", absolute)
	}
	ok := false
	var written []string
	defer func() {
		if !ok {
			for _, name := range written {
				_ = root.Remove(name)
			}
			_ = root.Remove("assets")
			if created {
				_ = os.Remove(absolute)
			}
		}
	}()
	for _, file := range files {
		name := filepath.FromSlash(file.RelativePath)
		if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return nil, err
		}
		parent, err := workspace.OpenDirectory(root, filepath.Dir(name))
		if err != nil {
			return nil, err
		}
		f, err := parent.OpenFile(filepath.Base(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		parent.Close()
		if err != nil {
			return nil, err
		}
		written = append(written, name)
		_, writeErr := f.Write(file.Content)
		if err := errors.Join(writeErr, f.Close()); err != nil {
			return nil, err
		}
	}
	ok = true
	return theme, nil
}
