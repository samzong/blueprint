package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/huh/v2"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/version"
	"github.com/samzong/blueprint/internal/workspace"
	htmlpreset "github.com/samzong/blueprint/presets/html"
	"github.com/spf13/cobra"
)

func (o Options) choosePreset(ctx context.Context) (string, error) {
	choices := []huh.Option[string]{
		huh.NewOption("html - Standalone HTML page", "html"),
		huh.NewOption("deck - Slides and presentation deck", "deck"),
		huh.NewOption("archive - Searchable Markdown site", "archive"),
		huh.NewOption("architecture - System architecture diagram", "architecture"),
	}
	value := "html"
	err := huh.NewForm(huh.NewGroup(huh.NewSelect[string]().Title("Select a Preset").Options(choices...).Value(&value))).WithInput(o.In).WithOutput(o.ttyOutput()).RunWithContext(ctx)
	return value, err
}

func createCommand(o Options) *cobra.Command {
	var output, theme string
	var noTheme, force bool
	cmd := &cobra.Command{Use: "new [preset] [directory]", Aliases: []string{"create"}, Short: "Create or rebuild an Artifact", Args: cobra.MaximumNArgs(2)}
	cmd.Flags().StringVar(&output, "output", "", "Output path for a compiled Preset")
	cmd.Flags().StringVar(&theme, "theme", "", "Apply a user Theme or legacy token preset")
	cmd.Flags().BoolVar(&noTheme, "no-theme", false, "Remove the user Theme snapshot")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite an existing non-compiler HTML output")
	cmd.MarkFlagsMutuallyExclusive("theme", "no-theme")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		id := ""
		if len(args) > 0 {
			id = args[0]
		} else {
			if !o.Interactive {
				return fmt.Errorf("pass a Preset: blueprint create <preset> [directory]")
			}
			var err error
			id, err = o.choosePreset(cmd.Context())
			if err != nil {
				return err
			}
		}
		dir := o.CWD
		if len(args) > 1 {
			dir = o.path(args[1])
		}
		return o.create(cmd.Context(), id, dir, output, theme, noTheme, force)
	}
	return cmd
}

func (o Options) create(ctx context.Context, id, dir, output, theme string, noTheme, force bool) (resultErr error) {
	p, ok := catalog.Lookup(catalog.PresetID(id))
	if !ok {
		if id == "app" || catalog.IsRetiredPreset(id) {
			return retiredPresetError(id)
		}
		return fmt.Errorf("unknown Preset %q", id)
	}
	if output != "" && !p.Spec().SupportsOutputFlag {
		return fmt.Errorf("%s does not support --output", id)
	}
	if theme != "" && noTheme {
		return fmt.Errorf("use --theme or --no-theme, not both")
	}
	missing, err := firstMissingDirectory(dir)
	if err != nil {
		return err
	}
	defer func() {
		if resultErr != nil && missing != "" {
			resultErr = errors.Join(resultErr, os.RemoveAll(missing))
		}
	}()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	boundary, err := workspace.OpenSafeRoot(dir)
	if err != nil {
		return err
	}
	boundary.Close()
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if err := workspace.AssertSafeSiteDirectory(dir); err != nil {
		return err
	}
	existing, err := workspace.ReadCompatibleManifest(dir, p.Spec().ID)
	if err != nil {
		return err
	}
	if existing != nil && existing.Deployment != nil && existing.Deployment.Credentials != nil {
		return fmt.Errorf("legacy credentials require migration before updating the Artifact")
	}
	createdOutputDir := ""
	if output != "" {
		output, createdOutputDir, err = o.validateOutputFileTracked(dir, output)
		if createdOutputDir != "" {
			defer func() {
				if resultErr != nil {
					resultErr = errors.Join(resultErr, os.RemoveAll(createdOutputDir))
				}
			}()
		}
		if err != nil {
			return err
		}
	}
	if p.Spec().ID != catalog.PresetHTML && !force {
		if output == "" {
			if err := guardProjectCompiledEntry(dir, "index.html", p.Spec().ID); err != nil {
				return err
			}
			if existing != nil && filepath.ToSlash(existing.Entry) != "index.html" {
				if err := guardProjectCompiledEntry(dir, existing.Entry, p.Spec().ID); err != nil {
					return err
				}
			}
		} else if rel, relErr := filepath.Rel(dir, output); relErr == nil && filepath.IsLocal(rel) {
			relSlash := filepath.ToSlash(rel)
			if err := guardProjectCompiledEntry(dir, relSlash, p.Spec().ID); err != nil {
				return err
			}
			if existing != nil && filepath.ToSlash(existing.Entry) != relSlash {
				if err := guardProjectCompiledEntry(dir, existing.Entry, p.Spec().ID); err != nil {
					return err
				}
			}
		} else {
			if err := guardExistingCompiledOutput(output, p.Spec().ID); err != nil {
				return err
			}
		}
	}
	if existing == nil && p.Spec().ID == catalog.PresetHTML && theme == "" {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Name() != ".blueprint" && entry.Name() != ".blueprint.json" && entry.Name() != ".DS_Store" {
				noTheme = true
				break
			}
		}
	}
	state, err := saveCreateState(dir)
	if err != nil {
		return err
	}
	defer state.root.Close()
	defer func() {
		if resultErr != nil {
			resultErr = errors.Join(resultErr, state.restore())
		}
	}()
	plan, err := themes.ResolveThemePlan(dir, p.Spec().ID, theme, noTheme)
	if err != nil {
		return err
	}
	if plan.RemoveSnapshot {
		if err := themes.RemoveSnapshot(dir); err != nil {
			return err
		}
	}
	if plan.ValidatedTheme != nil {
		if _, err := themes.ApplySnapshot(dir, plan.ValidatedTheme); err != nil {
			return err
		}
	}
	if existing != nil && (plan.RemoveSnapshot || plan.ValidatedTheme != nil) {
		existing.Theme = plan.ThemeRecord
		if err := workspace.WriteManifest(dir, existing); err != nil {
			return err
		}
	}
	entry, err := p.Create(catalog.BuildContext{Context: ctx, ProjectRoot: dir, OutputPath: output, ThemeID: plan.AnnouncedThemeID, NoTheme: noTheme, Version: version.Version})
	if err != nil {
		return err
	}
	absEntry, err := filepath.EvalSymlinks(entry)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(dir, absEntry)
	if err != nil {
		return err
	}
	if filepath.IsLocal(rel) {
		if _, err := workspace.RecordProject(dir, p.Spec().ID, entry, version.Version, workspace.RecordOptions{Theme: plan.ThemeRecord, ClearTheme: plan.RemoveSnapshot}); err != nil {
			return err
		}
	}
	if err := p.Check(catalog.CheckContext{Context: ctx, ProjectRoot: dir, EntryPath: entry}); err != nil {
		return err
	}
	if !filepath.IsLocal(rel) {
		if err := state.restore(); err != nil {
			return err
		}
	}

	if plan.SkippedDefaultID != "" {
		fmt.Fprintf(o.Err, "Skipped default theme %s (does not apply to %s)\n", tui.Line(plan.SkippedDefaultID), p.Spec().ID)
	}
	if plan.AnnouncedThemeID != "" {
		fmt.Fprintln(o.Out, "Using theme:", tui.Line(plan.AnnouncedThemeID))
	}
	fmt.Fprintln(o.Out, "Created", tui.Line(entry))
	fmt.Fprintf(o.Out, "Preview with: blueprint preview %q\n", tui.Line(entry))
	return nil
}

func (o Options) validateOutputFile(project, rawOutput string) (string, error) {
	resolved, _, err := o.validateOutputFileTracked(project, rawOutput)
	return resolved, err
}

func (o Options) validateOutputFileTracked(project, rawOutput string) (string, string, error) {
	if filepath.Separator == '\\' {
		rawOutput = strings.ReplaceAll(rawOutput, "/", string(filepath.Separator))
	}
	if !filepath.IsAbs(rawOutput) {
		cwd := o.CWD
		if cwd == "" {
			var err error
			cwd, err = os.Getwd()
			if err != nil {
				return "", "", err
			}
		}
		rawOutput = cwd + string(filepath.Separator) + rawOutput
	}
	separator := strings.LastIndexByte(rawOutput, byte(filepath.Separator))
	rawDir, baseName := rawOutput[:separator], rawOutput[separator+1:]
	if rawDir == filepath.VolumeName(rawOutput) {
		rawDir += string(filepath.Separator)
	}
	if baseName == "" || baseName == "." || baseName == ".." {
		return "", "", fmt.Errorf("output must name a file")
	}
	parent, resolvedDir, createdDir, err := htmlpreset.OutputDirectoryTracked(project, rawDir)
	if err != nil {
		return "", createdDir, err
	}
	defer parent.Close()
	if info, err := parent.Lstat(baseName); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			return "", createdDir, fmt.Errorf("%s: output must be a regular file without symbolic links", baseName)
		}
	} else if !os.IsNotExist(err) {
		return "", createdDir, err
	}
	return filepath.Join(resolvedDir, baseName), createdDir, nil
}
