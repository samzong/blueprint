package themes

import (
	"fmt"
	"io/fs"

	blueprint "github.com/samzong/blueprint"
)

const builtinReport = "technical-report"

func loadBuiltinTheme(id string) (*ValidatedTheme, error) {
	if id != builtinReport {
		return nil, fmt.Errorf("built-in theme %q: %w", id, fs.ErrNotExist)
	}
	root, err := fs.Sub(blueprint.EmbeddedSkillFS, "skill/blueprint/themes/"+id)
	if err != nil {
		return nil, err
	}
	var files []ThemeFile
	err = fs.WalkDir(root, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		files = append(files, ThemeFile{RelativePath: name, Content: content})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return validateFiles(files, id, "")
}
