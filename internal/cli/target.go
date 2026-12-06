package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"charm.land/huh/v2"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/spf13/cobra"
)

type target struct {
	Path      string
	Entry     string
	Project   *workspace.FoundProject
	Preset    catalog.Preset
	Directory bool
}

func projectFlag(cmd *cobra.Command) {
	cmd.Flags().String("project", "", "Select an Artifact by name or project ID")
}

func (o Options) selectTarget(ctx context.Context, args []string, project string) (*target, error) {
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
			return managedTarget(found)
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
					return managedTarget(found)
				}
			} else if !errors.Is(findErr, fs.ErrNotExist) {
				return nil, findErr
			}
			entry := path
			if info.IsDir() {
				entry = filepath.Join(path, "index.html")
			}
			return &target{Path: path, Entry: entry, Directory: info.IsDir()}, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	projects, err := workspace.ListProjects(ctx, o.CWD, workspace.ListOptions{})
	if err != nil {
		return nil, err
	}
	matches := []workspace.ProjectSummary{}
	for _, p := range projects {
		if p.Error == "" && (value == "" || p.Name == value || p.ProjectID == value || p.Path == o.path(value)) {
			matches = append(matches, p)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("Artifact %q not found under %s; pass its path", value, o.CWD)
	}
	if len(matches) > 1 && value != "" {
		return nil, fmt.Errorf("multiple Artifacts match %q; pass a path or project ID", value)
	}
	selected := matches[0].Path
	if value == "" {
		choices := make([]huh.Option[string], 0, len(matches))
		for _, p := range matches {
			choices = append(choices, huh.NewOption(tui.Line(p.Name)+" ["+tui.Line(p.Preset)+"] "+tui.Line(p.Path), p.Path))
		}
		form := huh.NewForm(huh.NewGroup(huh.NewSelect[string]().Title("Select an Artifact").Options(choices...).Value(&selected))).WithInput(o.In).WithOutput(o.ttyOutput())
		if err := form.RunWithContext(ctx); err != nil {
			return nil, err
		}
	}
	found, err := workspace.FindProject(selected)
	if err != nil {
		return nil, err
	}
	return managedTarget(found)
}

func managedTarget(p *workspace.FoundProject) (*target, error) {
	preset, ok := catalog.Lookup(p.Manifest.Preset)
	if !ok {
		return nil, fmt.Errorf("Preset %s is not registered", p.Manifest.Preset)
	}
	return &target{Path: p.Root, Entry: filepath.Join(p.Root, filepath.FromSlash(p.Manifest.Entry)), Project: p, Preset: preset, Directory: true}, nil
}
