package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/samzong/blueprint/presets/archive"
	"github.com/spf13/cobra"
)

type targetKind int

const (
	kindHTML targetKind = iota
	kindMarkdown
)

type targetAction string

const (
	actionPreview     targetAction = "Preview"
	actionDeploy      targetAction = "Deploy"
	actionUndeploy    targetAction = "Remove deployment"
	actionCheck       targetAction = "Check"
	actionExport      targetAction = "Export"
	actionCredentials targetAction = "Credentials"
)

func retiredTSXTargetError() error {
	return fmt.Errorf("TSX and JSX targets are retired. Author standalone HTML instead")
}

func retiredPresetError(id string) error {
	return fmt.Errorf("Preset %q is retired. Use \"html\" for interactive or status pages, or \"archive\" for Markdown sets", id)
}

type target struct {
	Path      string
	Entry     string
	Project   *workspace.FoundProject
	Preset    catalog.Preset
	Directory bool
	Kind      targetKind
}

func projectFlag(cmd *cobra.Command) {
	cmd.Flags().String("project", "", "Select an Artifact by name or project ID")
}

func pickerTitle(action targetAction) string {
	if action == "" {
		return "Select"
	}
	return string(action)
}

func (o Options) selectTarget(ctx context.Context, action targetAction, args []string, project string) (*target, error) {
	if len(args) > 0 && project != "" {
		return nil, fmt.Errorf("use a target or --project, not both")
	}
	value := ""
	if len(args) > 0 {
		value = args[0]
	}
	if project != "" {
		value = project
	}
	if project == "" && value == "" {
		found, err := workspace.FindProject(o.CWD)
		if err == nil {
			return managedTarget(found, action)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if !o.Interactive {
			return nil, fmt.Errorf("no Artifact selected; pass a target or --project <name>")
		}
	}
	if project == "" && value != "" {
		path := o.path(value)
		info, err := os.Lstat(path)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("target must not be a symbolic link")
			}
			path, err = filepath.EvalSymlinks(path)
			if err != nil {
				return nil, err
			}
			found, findErr := workspace.FindProject(path)
			if findErr == nil {
				entry := filepath.Join(found.Root, filepath.FromSlash(found.Manifest.Entry))
				if path == found.Root || path == entry {
					return managedTarget(found, action)
				}
			} else if !errors.Is(findErr, fs.ErrNotExist) {
				return nil, findErr
			}
			return unmanagedTarget(path, info.IsDir())
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	var projects []workspace.ProjectSummary
	var err error
	usedIndex := false
	if indexed, ok, idxErr := workspace.ListProjectsIndexed(ctx, o.CWD, workspace.ListOptions{}); idxErr == nil && ok {
		projects = indexed
		usedIndex = true
	} else {
		projects, err = workspace.ListProjects(ctx, o.CWD, workspace.ListOptions{})
		if err != nil {
			return nil, err
		}
	}
	if value == "" {
		if len(projects) == 0 && usedIndex {
			if fresh, freshErr := workspace.ListProjects(ctx, o.CWD, workspace.ListOptions{}); freshErr == nil {
				projects = fresh
			}
		}
		if len(projects) == 0 {
			return nil, fmt.Errorf("Artifact %q not found under %s; pass its path", value, o.CWD)
		}
		selected, err := tui.Pick(ctx, o.CWD, pickerTitle(action), projects, o.In, o.ttyOutput())
		if err != nil {
			return nil, err
		}
		found, err := workspace.FindProject(selected)
		if err != nil {
			return nil, err
		}
		return managedTarget(found, action)
	}
	findMatches := func(list []workspace.ProjectSummary) []workspace.ProjectSummary {
		out := []workspace.ProjectSummary{}
		for _, p := range list {
			if p.Error == "" && (p.Name == value || p.ProjectID == value || p.Path == o.path(value)) {
				out = append(out, p)
			}
		}
		return out
	}
	matches := findMatches(projects)
	if len(matches) == 0 && usedIndex {
		if fresh, freshErr := workspace.ListProjects(ctx, o.CWD, workspace.ListOptions{}); freshErr == nil {
			projects = fresh
			matches = findMatches(projects)
		}
	}
	if len(matches) == 0 {
		for _, p := range projects {
			if p.Error != "" && p.Path == o.path(value) {
				return nil, fmt.Errorf("Artifact at %s has an invalid manifest: %s", p.Path, p.Error)
			}
		}
		return nil, fmt.Errorf("Artifact %q not found under %s; pass its path", value, o.CWD)
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("multiple Artifacts match %q; pass a path or project ID", value)
	}
	found, err := workspace.FindProject(matches[0].Path)
	if err != nil {
		return nil, err
	}
	return managedTarget(found, action)
}

func unmanagedTarget(path string, isDir bool) (*target, error) {
	if !isDir {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".tsx", ".jsx":
			return nil, retiredTSXTargetError()
		case ".md", ".markdown":
			return &target{Path: path, Entry: path, Kind: kindMarkdown}, nil
		default:
			return &target{Path: path, Entry: path, Kind: kindHTML}, nil
		}
	}
	indexPath := filepath.Join(path, "index.html")
	if _, err := os.Lstat(indexPath); err == nil {
		return &target{Path: path, Entry: indexPath, Directory: true, Kind: kindHTML}, nil
	}
	for _, candidate := range []string{"src/main.tsx", "src/App.tsx", "main.tsx", "App.tsx", "index.tsx", "src/main.jsx", "src/App.jsx", "main.jsx", "App.jsx", "index.jsx"} {
		full := filepath.Join(path, filepath.FromSlash(candidate))
		if info, err := os.Lstat(full); err == nil && info.Mode().IsRegular() {
			return nil, retiredTSXTargetError()
		}
	}
	if archive.HasMarkdownFiles(path) {
		return &target{Path: path, Entry: path, Directory: true, Kind: kindMarkdown}, nil
	}
	return &target{Path: path, Entry: indexPath, Directory: true, Kind: kindHTML}, nil
}

func managedTarget(p *workspace.FoundProject, action targetAction) (*target, error) {
	preset, ok := catalog.Lookup(p.Manifest.Preset)
	if !ok {
		if catalog.IsRetiredPreset(string(p.Manifest.Preset)) {
			if action == actionCredentials || action == actionUndeploy {
				return &target{Path: p.Root, Entry: filepath.Join(p.Root, filepath.FromSlash(p.Manifest.Entry)), Project: p, Directory: true}, nil
			}
			return nil, retiredPresetError(string(p.Manifest.Preset))
		}
		return nil, fmt.Errorf("Preset %s is not registered", p.Manifest.Preset)
	}
	return &target{Path: p.Root, Entry: filepath.Join(p.Root, filepath.FromSlash(p.Manifest.Entry)), Project: p, Preset: preset, Directory: true}, nil
}
