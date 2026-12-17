package themes

import (
	"fmt"
	"path/filepath"

	"github.com/samzong/blueprint/internal/workspace"
)

func ProjectThemeRef(project, library string, scope ThemeScope, theme *ValidatedTheme) (*workspace.ThemeRef, error) {
	ref := &workspace.ThemeRef{Source: string(scope), ID: theme.ID, Version: theme.Metadata.Version, SHA256: theme.SHA256, Assets: ExportedAssets(theme)}
	if scope == ThemeScopeProject {
		projectBase, projectTail := canonicalizePath(project)
		libraryBase, libraryTail := canonicalizePath(library)
		root, err := filepath.Rel(filepath.Join(projectBase, projectTail), filepath.Join(libraryBase, libraryTail))
		if err != nil {
			return nil, err
		}
		ref.SourceRoot = filepath.ToSlash(root)
	}
	return ref, workspace.ValidateThemeRef(ref)
}

func ResolveProjectTheme(workingDir, project string, ref *workspace.ThemeRef) (*ValidatedTheme, *workspace.ThemeRef, error) {
	if ref == nil {
		return nil, nil, fmt.Errorf("Artifact does not record a Theme")
	}
	if err := workspace.ValidateThemeRef(ref); err != nil {
		return nil, nil, err
	}
	library := ProjectScopeForTarget(workingDir, project)
	var theme *ValidatedTheme
	var scope ThemeScope
	var err error
	switch ref.Source {
	case "builtin":
		scope = ThemeScopeBuiltin
		theme, err = loadBuiltinTheme(ref.ID)
	case "user":
		scope = ThemeScopeUser
		theme, err = LoadTrustedTheme(ref.ID)
	case "project":
		scope = ThemeScopeProject
		library = filepath.Clean(filepath.Join(project, filepath.FromSlash(ref.SourceRoot)))
		root, dir, openErr := openProjectThemesRoot(library, false)
		if openErr != nil {
			return nil, nil, openErr
		}
		theme, err = loadThemeFromStore(root, dir, ref.ID)
		root.Close()
	default:
		theme, scope, err = LoadTheme(library, ref.ID)
	}
	if err != nil {
		return nil, nil, err
	}
	next, err := ProjectThemeRef(project, library, scope, theme)
	return theme, next, err
}

func LoadAppliedTheme(workingDir, project string, ref *workspace.ThemeRef) (*ValidatedTheme, string) {
	theme, _, err := ResolveProjectTheme(workingDir, project, ref)
	if err != nil {
		return nil, fmt.Sprintf("recorded Theme %s is unavailable: %v", ref.ID, err)
	}
	if theme.SHA256 != ref.SHA256 {
		return nil, fmt.Sprintf("Theme %s differs from the last synchronized version; run blueprint theme sync %q", ref.ID, project)
	}
	return theme, ""
}
