package themes

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samzong/blueprint/internal/workspace"
)

func ProjectThemesDir(workingDir string) string {
	return filepath.Join(workingDir, ".blueprint", "themes")
}

func IsDirectProjectThemesDir(dir, workingDir string) bool {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(workingDir) == "" {
		return false
	}
	absDir, err1 := filepath.Abs(dir)
	absProj, err2 := filepath.Abs(ProjectThemesDir(workingDir))
	if err1 != nil || err2 != nil {
		return false
	}
	return equalPathString(filepath.Clean(absDir), filepath.Clean(absProj))
}

func ProjectScopeForTarget(workingDir, targetRoot string) string {
	if strings.TrimSpace(workingDir) == "" || strings.TrimSpace(targetRoot) == "" {
		return ""
	}
	absWork, err1 := filepath.Abs(workingDir)
	absTarget, err2 := filepath.Abs(targetRoot)
	if err1 != nil || err2 != nil {
		return ""
	}
	baseW, tailW := canonicalizePath(absWork)
	baseT, tailT := canonicalizePath(absTarget)
	fullW := filepath.Clean(filepath.Join(baseW, tailW))
	fullT := filepath.Clean(filepath.Join(baseT, tailT))
	if equalPathString(fullW, fullT) {
		return workingDir
	}
	rel, err := filepath.Rel(fullW, fullT)
	if err == nil && (rel == "." || filepath.IsLocal(rel)) {
		return workingDir
	}
	if equalPathString("a", "A") {
		relFolded, foldErr := filepath.Rel(strings.ToLower(fullW), strings.ToLower(fullT))
		if foldErr == nil && (relFolded == "." || filepath.IsLocal(relFolded)) {
			return workingDir
		}
	}
	return ""
}

func CheckProjectTheme(workingDir, id string) (*ThemeCheckReport, error) {
	projStore, projDir, err := openProjectThemesRoot(workingDir, false)
	if err != nil {
		return nil, err
	}
	defer projStore.Close()
	check := checkThemeInStore(projStore, projDir, id, ThemeScopeProject)
	return &ThemeCheckReport{Pass: check.Valid, Themes: []ThemeCheckEntry{check}}, nil
}

func openProjectThemesRoot(workingDir string, create bool) (*os.Root, string, error) {
	if strings.TrimSpace(workingDir) == "" {
		return nil, "", fs.ErrNotExist
	}
	absWork, err := filepath.Abs(workingDir)
	if err != nil {
		return nil, "", err
	}
	cleanWork := filepath.Clean(absWork)
	if create && filepath.Dir(cleanWork) == cleanWork {
		return nil, "", fmt.Errorf("%s: broad system directory cannot host project themes", workingDir)
	}
	workRoot, err := workspace.OpenSafeRoot(cleanWork)
	if err != nil {
		return nil, "", err
	}
	defer workRoot.Close()
	targetDir := filepath.Join(cleanWork, ".blueprint", "themes")
	if !create {
		bpInfo, err := workRoot.Lstat(".blueprint")
		if err != nil {
			return nil, "", err
		}
		if !bpInfo.IsDir() || bpInfo.Mode()&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("%s: expected a real directory", filepath.Join(cleanWork, ".blueprint"))
		}
		bpRoot, err := workspace.OpenDirectory(workRoot, ".blueprint")
		if err != nil {
			return nil, "", err
		}
		defer bpRoot.Close()
		thInfo, err := bpRoot.Lstat("themes")
		if err != nil {
			return nil, "", err
		}
		if !thInfo.IsDir() || thInfo.Mode()&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("%s: expected a real directory", targetDir)
		}
		store, err := workspace.OpenDirectory(bpRoot, "themes")
		if err != nil {
			return nil, "", err
		}
		return store, targetDir, nil
	}
	if err := workRoot.Mkdir(".blueprint", 0755); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, "", err
	}
	bpRoot, err := workspace.OpenDirectory(workRoot, ".blueprint")
	if err != nil {
		return nil, "", err
	}
	defer bpRoot.Close()
	if err := bpRoot.Mkdir("themes", 0755); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, "", err
	}
	store, err := workspace.OpenDirectory(bpRoot, "themes")
	if err != nil {
		return nil, "", err
	}
	return store, targetDir, nil
}

func loadThemeFromStore(store *os.Root, storeDir, id string) (*ValidatedTheme, error) {
	if err := AssertValidThemeID(id); err != nil {
		return nil, err
	}
	root, err := workspace.OpenDirectory(store, id)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files, err := readThemeFiles(root, ".")
	if err != nil {
		return nil, err
	}
	validated, err := validateFiles(files, id, filepath.Join(storeDir, id))
	if err != nil {
		return nil, err
	}
	return validated, nil
}

func LoadTheme(workingDir, id string) (*ValidatedTheme, ThemeScope, error) {
	if err := AssertValidThemeID(id); err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(workingDir) != "" {
		projStore, projDir, err := openProjectThemesRoot(workingDir, false)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, "", err
		}
		if err == nil {
			_, statErr := projStore.Lstat(id)
			if statErr == nil {
				validated, loadErr := loadThemeFromStore(projStore, projDir, id)
				projStore.Close()
				return validated, ThemeScopeProject, loadErr
			}
			projStore.Close()
			if !errors.Is(statErr, fs.ErrNotExist) {
				return nil, "", statErr
			}
		}
	}
	validated, err := LoadTrustedTheme(id)
	if err != nil {
		return nil, "", err
	}
	return validated, ThemeScopeUser, nil
}

func LoadScopedTheme(workingDir, id string) (*ValidatedTheme, error) {
	theme, _, err := LoadTheme(workingDir, id)
	return theme, err
}

func HasScopedTheme(workingDir, id string) (bool, error) {
	if err := AssertValidThemeID(id); err != nil {
		return false, err
	}
	if strings.TrimSpace(workingDir) != "" {
		projStore, _, err := openProjectThemesRoot(workingDir, false)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		if err == nil {
			_, statErr := projStore.Lstat(id)
			projStore.Close()
			if statErr == nil {
				return true, nil
			}
			if !errors.Is(statErr, fs.ErrNotExist) {
				return false, statErr
			}
		}
	}
	userStore, _, err := trustedThemesRoot()
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, statErr := userStore.Lstat(id)
	userStore.Close()
	if statErr == nil {
		return true, nil
	}
	if errors.Is(statErr, fs.ErrNotExist) {
		return false, nil
	}
	return false, statErr
}

func SetDefaultThemeIn(workingDir, id string) (*ValidatedTheme, error) {
	theme, err := SetDefaultTheme(id)
	if err != nil && errors.Is(err, fs.ErrNotExist) && strings.TrimSpace(workingDir) != "" {
		if projStore, _, pErr := openProjectThemesRoot(workingDir, false); pErr == nil {
			_, statErr := projStore.Lstat(id)
			projStore.Close()
			if statErr == nil {
				return nil, fmt.Errorf("theme %q is project-scoped (.blueprint/themes); install it into the user Themes directory before setting a global default, or pass --theme %s", id, id)
			}
		}
	}
	return theme, err
}

func readStoreThemeNames(store *os.Root) ([]string, error) {
	file, err := store.Open(".")
	if err != nil {
		return nil, err
	}
	entries, err := file.ReadDir(-1)
	file.Close()
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, entry := range entries {
		if entry.Name() == ".DS_Store" && entry.Type().IsRegular() {
			continue
		}
		names = append(names, entry.Name())
	}
	return names, nil
}

func checkThemeInStore(store *os.Root, storeDir, id string, scope ThemeScope) ThemeCheckEntry {
	check := ThemeCheckEntry{ID: id, Scope: scope, Failures: []string{}}
	validated, err := loadThemeFromStore(store, storeDir, id)
	if err != nil {
		check.Failures = append(check.Failures, err.Error())
		return check
	}
	check.Valid, check.SHA256 = true, &validated.SHA256
	check.Mode, check.Description, check.Contrast, check.Version = validated.Metadata.Mode, validated.Metadata.Description, validated.Contrast, validated.Metadata.Version
	check.HasBrandAssets, check.HasThemeJSON = validated.HasBrandAssets, validated.HasThemeJSON
	if validated.Metadata.Kind != "" {
		k := validated.Metadata.Kind
		check.Kind = &k
	}
	return check
}

type scopedThemeTarget struct {
	store *os.Root
	dir   string
	scope ThemeScope
}

func CheckThemes(workingDir string, ids ...string) (*ThemeCheckReport, error) {
	if len(ids) > 1 {
		return nil, fmt.Errorf("expected at most one theme id")
	}
	if len(ids) == 1 {
		id := ids[0]
		if strings.TrimSpace(workingDir) != "" {
			projStore, projDir, err := openProjectThemesRoot(workingDir, false)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			if err == nil {
				_, statErr := projStore.Lstat(id)
				if statErr == nil {
					check := checkThemeInStore(projStore, projDir, id, ThemeScopeProject)
					projStore.Close()
					return &ThemeCheckReport{Pass: check.Valid, Themes: []ThemeCheckEntry{check}}, nil
				}
				projStore.Close()
				if !errors.Is(statErr, fs.ErrNotExist) {
					return nil, statErr
				}
			}
		}
		userStore, userDir, err := trustedThemesRoot()
		if err != nil {
			return nil, err
		}
		defer userStore.Close()
		check := checkThemeInStore(userStore, userDir, id, ThemeScopeUser)
		return &ThemeCheckReport{Pass: check.Valid, Themes: []ThemeCheckEntry{check}}, nil
	}
	var projStore *os.Root
	var projDir string
	if strings.TrimSpace(workingDir) != "" {
		var err error
		projStore, projDir, err = openProjectThemesRoot(workingDir, false)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if projStore != nil {
			defer projStore.Close()
		}
	}
	userStore, userDir, userErr := trustedThemesRoot()
	if userErr != nil && !errors.Is(userErr, fs.ErrNotExist) {
		return nil, userErr
	}
	if userStore != nil {
		defer userStore.Close()
	}
	targets := map[string]scopedThemeTarget{}
	if userStore != nil {
		names, err := readStoreThemeNames(userStore)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			targets[name] = scopedThemeTarget{store: userStore, dir: userDir, scope: ThemeScopeUser}
		}
	}
	if projStore != nil {
		if userStore != nil && sameDirPath(projDir, userDir) {
			for name, target := range targets {
				target.scope = ThemeScopeProject
				targets[name] = target
			}
		} else {
			names, err := readStoreThemeNames(projStore)
			if err != nil {
				return nil, err
			}
			for _, name := range names {
				targets[name] = scopedThemeTarget{store: projStore, dir: projDir, scope: ThemeScopeProject}
			}
		}
	}
	names := make([]string, 0, len(targets))
	for name := range targets {
		names = append(names, name)
	}
	sort.Strings(names)
	report := &ThemeCheckReport{Pass: true, Themes: []ThemeCheckEntry{}}
	for _, id := range names {
		target := targets[id]
		check := checkThemeInStore(target.store, target.dir, id, target.scope)
		if !check.Valid {
			report.Pass = false
		}
		report.Themes = append(report.Themes, check)
	}
	return report, nil
}

func ListThemes(workingDir string) ([]ThemeListEntry, error) {
	config, err := ReadUserConfig()
	if err != nil {
		return nil, err
	}
	report, err := CheckThemes(workingDir)
	if err != nil {
		return nil, err
	}
	entries := []ThemeListEntry{}
	for _, check := range report.Themes {
		entry := ThemeListEntry{
			ID:             check.ID,
			Scope:          check.Scope,
			Valid:          check.Valid,
			SHA256:         check.SHA256,
			HasBrandAssets: check.HasBrandAssets,
			HasThemeJSON:   check.HasThemeJSON,
			Error:          strings.Join(check.Failures, "; "),
		}
		entry.Default = check.Scope == ThemeScopeUser && config.Defaults != nil && config.Defaults.HTML == check.ID
		if check.Version != "" {
			entry.Version = &check.Version
		}
		if check.Description != "" {
			entry.Description = &check.Description
		}
		if check.Mode != "" {
			mode := string(check.Mode)
			entry.Mode = &mode
		}
		if check.Kind != nil {
			k := string(*check.Kind)
			entry.Kind = &k
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
