package htmlsite

import (
	"context"
	"fmt"
	"html"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	blueprint "github.com/samzong/blueprint"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
)

var scaffoldToken = regexp.MustCompile(`__PROJECT_[A-Z0-9_]+__`)
var nameSeparator = regexp.MustCompile(`[^a-z0-9._-]+`)

func RunContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func Scaffold(project, preset string) error {
	return scaffold(project, preset, "")
}

func scaffold(project, preset, themeID string) error {
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	if !onlyProjectMetadata(entries) {
		return nil
	}
	absolute, err := filepath.Abs(project)
	if err != nil {
		return err
	}
	title := strings.NewReplacer("-", " ", "_", " ").Replace(filepath.Base(absolute))
	name := strings.Trim(nameSeparator.ReplaceAllString(strings.ToLower(filepath.Base(absolute)), "-"), "-")
	if name == "" {
		name = "blueprint-project"
	}
	themeHead, baseTokens := "", "--bp-bg: #ffffff; --bp-surface: #f5f5f5; --bp-fg: #111111; --bp-muted: #525252; --bp-border: #d4d4d4; --bp-accent: #111111; "
	if themeID != "" {
		theme, err := themes.ValidateTheme(filepath.Join(project, ".blueprint", "theme"), themeID)
		if err != nil {
			return err
		}
		themeHead = "<style>@layer runtime, theme;\n@layer theme {:where(:root){" + baseTokens + "}" + themes.PaletteTokenCSS(theme.Metadata.Palettes) + "}</style>\n"
		baseTokens = ""
		for _, file := range theme.Files {
			if file.RelativePath == "assets/theme.css" {
				themeHead += "<link rel=\"stylesheet\" href=\"./assets/theme/theme.css\">\n"
			}
		}
		themeHead += "<link rel=\"stylesheet\" href=\"./assets/custom.css\">\n"
		for _, file := range theme.Files {
			if file.RelativePath == "assets/theme.js" {
				themeHead += "<script src=\"./assets/theme/theme.js\" defer></script>\n"
			}
		}
	}
	templateRoot := "assets/templates/" + preset
	return fs.WalkDir(blueprint.EmbeddedAssetsFS, templateRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel := strings.TrimPrefix(path, templateRoot)
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" {
			return nil
		}
		if d.IsDir() {
			return root.MkdirAll(filepath.FromSlash(rel), 0755)
		}
		data, err := blueprint.EmbeddedAssetsFS.ReadFile(path)
		if err != nil {
			return err
		}
		replacement := func(value string) string { return value }
		switch filepath.Ext(rel) {
		case ".html":
			replacement = html.EscapeString
		}
		data = []byte(strings.NewReplacer("__PROJECT_TITLE__", replacement(title), "__PROJECT_NAME__", replacement(name), "__THEME_HEAD__", themeHead, "__BASE_TOKENS__", baseTokens).Replace(string(data)))
		file, err := root.OpenFile(filepath.FromSlash(rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		_, err = file.Write(data)
		closeErr := file.Close()
		if err != nil {
			return err
		}
		return closeErr
	})
}

func onlyProjectMetadata(entries []fs.DirEntry) bool {
	for _, entry := range entries {
		switch entry.Name() {
		case ".blueprint", workspace.ManifestFilename, ".DS_Store":
		default:
			return false
		}
	}
	return true
}

func Read(project, name string) ([]byte, error) {
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.ReadRegularFile(root, name, 0)
}

func ReadEntry(project, entry string) ([]byte, error) {
	if entry == "" {
		entry = "index.html"
	}
	if filepath.Separator == '\\' {
		entry = strings.ReplaceAll(entry, "/", string(filepath.Separator))
	}
	if !filepath.IsAbs(entry) {
		if !filepath.IsLocal(entry) {
			return nil, fmt.Errorf("entry must stay inside the project")
		}
		entry = project + string(filepath.Separator) + entry
	}
	rawDir, baseName, err := splitFilePath(entry)
	if err != nil {
		return nil, err
	}
	parent, _, _, err := openDirectory(project, rawDir, false)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	return workspace.ReadRegularFile(parent, baseName, 0)
}

func splitFilePath(path string) (string, string, error) {
	separator := strings.LastIndexByte(path, byte(filepath.Separator))
	if separator < 0 {
		return "", "", fmt.Errorf("path must name a file in a directory")
	}
	rawDir, baseName := path[:separator], path[separator+1:]
	if rawDir == filepath.VolumeName(path) {
		rawDir += string(filepath.Separator)
	}
	if baseName == "" || baseName == "." || baseName == ".." {
		return "", "", fmt.Errorf("path must name a file")
	}
	return rawDir, baseName, nil
}

func CheckContent(entry string, data []byte, allowLocal bool) error {
	if scaffoldToken.Match(data) {
		return fmt.Errorf("%s: unresolved project tokens", entry)
	}
	if err := htmlkit.CheckDocumentBasics(entry, data); err != nil {
		return err
	}
	assets, err := htmlkit.CheckExternalHTML(entry, data, allowLocal)
	if err != nil {
		return err
	}
	for _, asset := range assets {
		parsed, err := url.Parse(asset)
		if err != nil {
			return err
		}
		for _, part := range strings.Split(strings.ReplaceAll(parsed.Path, "\\", "/"), "/") {
			if (strings.HasPrefix(part, ".") && part != "." && part != "..") || part == "node_modules" {
				return fmt.Errorf("%s: asset %q is excluded from publication", entry, asset)
			}
		}
	}
	return nil
}

func WriteOutput(project, output string, data []byte) (string, error) {
	if output == "" {
		output = "index.html"
	}
	if filepath.Separator == '\\' {
		output = strings.ReplaceAll(output, "/", string(filepath.Separator))
	}
	if !filepath.IsAbs(output) {
		if !filepath.IsLocal(output) {
			return "", fmt.Errorf("output must stay inside the project")
		}
		output = project + string(filepath.Separator) + output
	}
	rawDir, baseName, err := splitFilePath(output)
	if err != nil {
		return "", err
	}
	parent, resolvedDir, err := OutputDirectory(project, rawDir)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	err = workspace.AtomicWrite(parent, baseName, data, 0644)
	return filepath.Join(resolvedDir, baseName), err
}

func OutputDirectory(project, rawPath string) (*os.Root, string, error) {
	root, resolved, _, err := openDirectory(project, rawPath, true)
	return root, resolved, err
}

func OutputDirectoryTracked(project, rawPath string) (*os.Root, string, string, error) {
	return openDirectory(project, rawPath, true)
}

func openDirectory(project, rawPath string, create bool) (*os.Root, string, string, error) {
	if filepath.Separator == '\\' {
		rawPath = strings.ReplaceAll(rawPath, "/", string(filepath.Separator))
	}
	projectRoot, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return nil, "", "", err
	}
	defer projectRoot.Close()
	projectInfo, err := projectRoot.Stat(".")
	if err != nil {
		return nil, "", "", err
	}
	absProject, err := filepath.Abs(project)
	if err != nil {
		return nil, "", "", err
	}
	if rawPath == "" {
		return nil, "", "", fmt.Errorf("output directory must not be empty")
	}
	if !filepath.IsAbs(rawPath) {
		wd, err := os.Getwd()
		if err != nil {
			return nil, "", "", err
		}
		rawPath = wd + string(filepath.Separator) + rawPath
	}
	volume := filepath.VolumeName(rawPath) + string(filepath.Separator)
	queue := strings.Split(strings.TrimPrefix(rawPath, volume), string(filepath.Separator))
	current, hops := volume, 0
	for {
		for len(queue) > 0 && (queue[0] == "" || queue[0] == ".") {
			queue = queue[1:]
		}
		info, err := os.Lstat(current)
		if err != nil {
			return nil, "", "", err
		}
		if os.SameFile(projectInfo, info) {
			if len(queue) > 0 && queue[0] == ".." {
				queue = queue[1:]
				current = filepath.Dir(current)
				continue
			}
			for _, segment := range queue {
				if segment == ".." {
					return nil, "", "", fmt.Errorf("output must not traverse project directories")
				}
			}
			root, err := projectRoot.OpenRoot(".")
			if err != nil {
				return nil, "", "", err
			}
			return makeDirectories(root, absProject, queue, create)
		}
		if len(queue) == 0 {
			root, err := workspace.OpenSafeRoot(current)
			return root, current, "", err
		}
		seg := queue[0]
		queue = queue[1:]
		if seg == ".." {
			current = filepath.Dir(current)
			continue
		}
		nextPath := filepath.Join(current, seg)
		nextInfo, err := os.Lstat(nextPath)
		if os.IsNotExist(err) {
			if !create {
				return nil, "", "", err
			}
			for _, segment := range queue {
				if segment == ".." {
					return nil, "", "", fmt.Errorf("output must not traverse missing directories")
				}
			}
			root, err := workspace.OpenSafeRoot(current)
			if err != nil {
				return nil, "", "", err
			}
			return makeDirectories(root, current, append([]string{seg}, queue...), create)
		}
		if err != nil {
			return nil, "", "", err
		}
		if nextInfo.Mode()&os.ModeSymlink != 0 {
			hops++
			if hops > 40 {
				return nil, "", "", fmt.Errorf("output directory exceeds 40 symbolic links")
			}
			linkTarget, err := os.Readlink(nextPath)
			if err != nil {
				return nil, "", "", err
			}
			if filepath.Separator == '\\' {
				linkTarget = strings.TrimPrefix(linkTarget, `\\?\`)
				linkTarget = strings.ReplaceAll(linkTarget, "/", string(filepath.Separator))
			}
			if filepath.IsAbs(linkTarget) {
				vol := filepath.VolumeName(linkTarget) + string(filepath.Separator)
				queue = append(strings.Split(strings.TrimPrefix(linkTarget, vol), string(filepath.Separator)), queue...)
				current = vol
			} else {
				queue = append(strings.Split(linkTarget, string(filepath.Separator)), queue...)
			}
			continue
		}
		if !nextInfo.IsDir() {
			return nil, "", "", fmt.Errorf("%s: expected a directory", nextPath)
		}
		current = nextPath
	}
}

func makeDirectories(root *os.Root, path string, segments []string, create bool) (*os.Root, string, string, error) {
	cleanSegs := []string{path}
	createdDir := ""
	for _, part := range segments {
		if part == "" || part == "." {
			continue
		}
		if create {
			err := root.Mkdir(part, 0755)
			if err == nil && createdDir == "" {
				createdDir = filepath.Join(append(append([]string(nil), cleanSegs...), part)...)
			} else if err != nil && !os.IsExist(err) {
				root.Close()
				return nil, "", createdDir, err
			}
		}
		next, err := workspace.OpenDirectory(root, part)
		root.Close()
		if err != nil {
			return nil, "", createdDir, err
		}
		root = next
		cleanSegs = append(cleanSegs, part)
	}
	return root, filepath.Join(cleanSegs...), createdDir, nil
}

func PrepareStageDirectory(project, dst string) (*os.Root, string, error) {
	target, resolvedDst, err := OutputDirectory(project, dst)
	if err != nil {
		return nil, "", err
	}
	absProject, err := filepath.Abs(project)
	if err != nil {
		target.Close()
		return nil, "", err
	}
	canonProject, err := filepath.EvalSymlinks(absProject)
	if err != nil {
		target.Close()
		return nil, "", err
	}
	targetInfo, err := target.Stat(".")
	if err != nil {
		target.Close()
		return nil, "", err
	}
	for anc := canonProject; ; anc = filepath.Dir(anc) {
		ancInfo, err := os.Stat(anc)
		if err != nil {
			target.Close()
			return nil, "", err
		}
		if os.SameFile(ancInfo, targetInfo) {
			target.Close()
			return nil, "", fmt.Errorf("destination must not contain the project")
		}
		if filepath.Dir(anc) == anc {
			break
		}
	}
	if canonDst, err := filepath.EvalSymlinks(resolvedDst); err == nil {
		resolvedDst = canonDst
	}
	return target, resolvedDst, nil
}
