package html

import (
	"context"
	"encoding/json"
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
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	if len(entries) != 0 {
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
		case ".ts", ".tsx":
			replacement = func(value string) string {
				encoded, _ := json.Marshal(value)
				return string(encoded[1 : len(encoded)-1])
			}
		}
		data = []byte(strings.NewReplacer("__PROJECT_TITLE__", replacement(title), "__PROJECT_NAME__", replacement(name)).Replace(string(data)))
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

func Read(project, name string) ([]byte, error) {
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.ReadRegularFile(root, name, 0)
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
	if !filepath.IsAbs(output) {
		if !filepath.IsLocal(output) {
			return "", fmt.Errorf("output must stay inside the project")
		}
		output = filepath.Join(project, output)
	}
	absolute, err := filepath.Abs(output)
	if err != nil {
		return "", err
	}
	parent, err := makeDirectory(filepath.Dir(absolute))
	if err != nil {
		return "", err
	}
	defer parent.Close()
	err = workspace.AtomicWrite(parent, filepath.Base(absolute), data, 0644)
	return absolute, err
}

func makeDirectory(path string) (*os.Root, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	temporary, err := filepath.Abs(os.TempDir())
	if err != nil {
		return nil, err
	}
	if rel, e := filepath.Rel(temporary, absolute); e == nil && (rel == "." || filepath.IsLocal(rel)) {
		canonical, err := filepath.EvalSymlinks(temporary)
		if err != nil {
			return nil, err
		}
		absolute = filepath.Join(canonical, rel)
	}
	volume := filepath.VolumeName(absolute) + string(filepath.Separator)
	root, err := workspace.OpenSafeRoot(volume)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(absolute, volume), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		if err = root.Mkdir(part, 0755); err != nil && !os.IsExist(err) {
			root.Close()
			return nil, err
		}
		next, err := workspace.OpenDirectory(root, part)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}
