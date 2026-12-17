package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/diagram"
	"github.com/samzong/blueprint/internal/htmlsite"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/version"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/spf13/cobra"
)

func initCommand(o Options) *cobra.Command {
	var noTheme bool
	var theme string
	cmd := &cobra.Command{
		Use:     "init [directory]",
		Aliases: []string{"new"},
		Short:   "Initialize or adopt a Blueprint Artifact",
		Args:    cobra.MaximumNArgs(1),
	}
	cmd.Flags().StringVar(&theme, "theme", "", "Apply a Theme by ID")
	cmd.Flags().BoolVar(&noTheme, "no-theme", false, "Clear the project Theme reference and managed assets")
	cmd.MarkFlagsMutuallyExclusive("theme", "no-theme")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		dir := o.CWD
		if len(args) > 0 {
			dir = o.path(args[0])
		}
		return o.initArtifact(cmd.Context(), dir, theme, noTheme)
	}
	return cmd
}

func (o Options) initArtifact(ctx context.Context, dir, theme string, noTheme bool) (resultErr error) {
	if theme != "" && noTheme {
		return fmt.Errorf("use --theme or --no-theme, not both")
	}
	if rawInfo, statErr := os.Lstat(dir); statErr == nil && !rawInfo.IsDir() {
		if rawInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("target must not be a symbolic link")
		}
		if !strings.EqualFold(filepath.Ext(dir), ".svg") {
			return fmt.Errorf("init expects a project directory or Blueprint .svg file")
		}
		return o.adoptSVGArtifact(ctx, filepath.Dir(dir), filepath.Base(dir), theme, noTheme)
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
	if err := os.MkdirAll(dir, 0o755); err != nil {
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
	existing, err := workspace.ReadManifest(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if existing != nil && existing.Deployment != nil && existing.Deployment.Credentials != nil {
		return fmt.Errorf("legacy deployment credentials must be migrated before updating the project (run \"blueprint deploy\")")
	}
	if existing != nil && strings.EqualFold(filepath.Ext(existing.Entry), ".svg") {
		return o.adoptSVGArtifact(ctx, dir, filepath.FromSlash(existing.Entry), theme, noTheme)
	}
	if _, idxErr := os.Lstat(filepath.Join(dir, "index.html")); errors.Is(idxErr, os.ErrNotExist) {
		if svgName, findErr := diagram.FindDirectorySVG(dir); findErr == nil {
			return o.adoptSVGArtifact(ctx, dir, svgName, theme, noTheme)
		} else if !errors.Is(findErr, fs.ErrNotExist) {
			return findErr
		}
	}
	if existing == nil && theme == "" {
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
	plan, err := themes.ResolveThemePlanIn(o.CWD, dir, theme, noTheme)
	if err != nil {
		return err
	}
	hasManagedAssets := existing != nil && existing.Theme != nil && len(existing.Theme.Assets) > 0
	if plan.ValidatedTheme != nil || (plan.ClearTheme && hasManagedAssets) {
		var previousTheme *workspace.ThemeRef
		if existing != nil {
			previousTheme = existing.Theme
		}
		if err := themes.CheckManagedAssets(dir, previousTheme); err != nil {
			return err
		}
		if plan.ClearTheme {
			root, err := workspace.OpenSafeRoot(dir)
			if err != nil {
				return err
			}
			err = root.RemoveAll("assets/theme")
			root.Close()
			if err != nil {
				return err
			}
		}
	}
	if plan.ClearTheme {
		if err := themes.RemoveSnapshot(dir); err != nil {
			return err
		}
	}
	if plan.ValidatedTheme != nil {
		if _, err := os.Lstat(filepath.Join(dir, ".blueprint", "theme")); err == nil {
			return fmt.Errorf("run blueprint theme sync %q to migrate the legacy Theme snapshot before applying a Theme", dir)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	initRes, err := htmlsite.Init(ctx, dir, plan.ValidatedTheme)
	if err != nil {
		return err
	}
	if plan.ValidatedTheme != nil {
		plan.ThemeRecord.Assets, err = themes.ExportAssets(dir, plan.ValidatedTheme)
		if err != nil {
			return err
		}
		root, err := workspace.OpenSafeRoot(dir)
		if err != nil {
			return err
		}
		assets, err := workspace.OpenDirectory(root, "assets")
		root.Close()
		if err != nil {
			return err
		}
		custom, err := assets.OpenFile("custom.css", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		assets.Close()
		if err == nil {
			err = custom.Close()
		} else if errors.Is(err, fs.ErrExist) {
			err = nil
		}
		if err != nil {
			return err
		}
	}
	if _, err := workspace.RecordProject(dir, initRes.EntryPath, version.Version, workspace.RecordOptions{
		Theme:      plan.ThemeRecord,
		ClearTheme: plan.ClearTheme,
	}); err != nil {
		return err
	}
	workspace.IndexProjectPath(dir)

	if plan.AnnouncedThemeID != "" {
		fmt.Fprintln(o.Out, "Using theme:", tui.Line(plan.AnnouncedThemeID))
	}
	if initRes.Adopted {
		fmt.Fprintf(o.Out, "Adopted existing Artifact %s\n", tui.Line(initRes.EntryPath))
	} else {
		fmt.Fprintf(o.Out, "Scaffolded Artifact %s\n", tui.Line(dir))
	}
	fmt.Fprintf(o.Out, "Preview with: blueprint preview %q\n", tui.Line(initRes.EntryPath))
	return nil
}

func (o Options) adoptSVGArtifact(ctx context.Context, dir, svgRel, theme string, noTheme bool) error {
	if theme != "" {
		return fmt.Errorf("SVG diagram Artifacts do not use Themes; omit --theme")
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
	if _, gitErr := os.Lstat(filepath.Join(dir, ".git")); gitErr == nil {
		return fmt.Errorf("refusing to adopt a Git repository root")
	} else if !errors.Is(gitErr, os.ErrNotExist) {
		return gitErr
	}
	existing, err := workspace.ReadManifest(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if existing != nil && existing.Deployment != nil && existing.Deployment.Credentials != nil {
		return fmt.Errorf("legacy deployment credentials must be migrated before updating the project (run \"blueprint deploy\")")
	}
	svgSlash := filepath.ToSlash(svgRel)
	if existing != nil && existing.Entry != "" && svgSlash != existing.Entry {
		if _, existErr := os.Lstat(filepath.Join(dir, filepath.FromSlash(existing.Entry))); existErr == nil {
			return fmt.Errorf("refusing to replace existing project entry %q with %q", existing.Entry, svgSlash)
		}
	}
	entryAbs, err := validateManagedEntryPath(dir, svgSlash)
	if err != nil {
		return err
	}
	if _, err := diagram.CheckFile(ctx, entryAbs); err != nil {
		return err
	}
	if noTheme {
		if err := themes.RemoveSnapshot(dir); err != nil {
			return err
		}
	}
	if _, err := workspace.RecordProject(dir, entryAbs, version.Version, workspace.RecordOptions{
		ClearTheme: noTheme,
	}); err != nil {
		return err
	}
	workspace.IndexProjectPath(dir)
	fmt.Fprintf(o.Out, "Adopted existing SVG Artifact %s\n", tui.Line(entryAbs))
	fmt.Fprintf(o.Out, "Preview with: blueprint preview %q\n", tui.Line(entryAbs))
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
	parent, resolvedDir, createdDir, err := htmlsite.OutputDirectoryTracked(project, rawDir)
	if err != nil {
		return "", "", err
	}
	defer parent.Close()
	if info, err := parent.Lstat(baseName); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			if createdDir != "" {
				_ = os.RemoveAll(createdDir)
			}
			return "", "", fmt.Errorf("%s: output must be a regular file without symbolic links", baseName)
		}
	} else if !os.IsNotExist(err) {
		if createdDir != "" {
			_ = os.RemoveAll(createdDir)
		}
		return "", "", err
	}
	return filepath.Join(resolvedDir, baseName), createdDir, nil
}
