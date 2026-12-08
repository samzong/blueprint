package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"charm.land/huh/v2"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/diagram"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/version"
	"github.com/samzong/blueprint/internal/workspace"
	htmlpreset "github.com/samzong/blueprint/presets/html"
	"github.com/spf13/cobra"
)

func (o Options) chooseKind(ctx context.Context) (catalog.Kind, error) {
	choices := []huh.Option[string]{
		huh.NewOption("page - Standalone HTML page", string(catalog.KindPage)),
		huh.NewOption("slides - 16:9 stage presentation deck", string(catalog.KindSlides)),
		huh.NewOption("docs - Searchable Markdown documentation site", string(catalog.KindDocs)),
	}
	value := string(catalog.KindPage)
	err := huh.NewForm(huh.NewGroup(huh.NewSelect[string]().Title("Select an Artifact kind").Options(choices...).Value(&value))).WithInput(o.In).WithOutput(o.ttyOutput()).RunWithContext(ctx)
	return catalog.Kind(value), err
}

func initCommand(o Options) *cobra.Command {
	var slidesFlag, docsFlag, noTheme bool
	var theme string
	cmd := &cobra.Command{
		Use:     "init [directory]",
		Aliases: []string{"new"},
		Short:   "Initialize or adopt a Blueprint Artifact",
		Args:    cobra.MaximumNArgs(1),
	}
	cmd.Flags().BoolVar(&slidesFlag, "slides", false, "Initialize a 16:9 Reveal.js slides project")
	cmd.Flags().BoolVar(&docsFlag, "docs", false, "Initialize a searchable Markdown docs project")
	cmd.Flags().StringVar(&theme, "theme", "", "Apply a user Theme")
	cmd.Flags().BoolVar(&noTheme, "no-theme", false, "Remove the user Theme snapshot")
	cmd.MarkFlagsMutuallyExclusive("slides", "docs")
	cmd.MarkFlagsMutuallyExclusive("theme", "no-theme")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		kind := catalog.KindPage
		if slidesFlag {
			kind = catalog.KindSlides
		} else if docsFlag {
			kind = catalog.KindDocs
		}
		dir := o.CWD
		if len(args) > 0 {
			dir = o.path(args[0])
		}
		return o.initArtifact(cmd.Context(), kind, dir, theme, noTheme)
	}
	return cmd
}

func buildCommand(o Options) *cobra.Command {
	var output, theme string
	var noTheme bool
	cmd := &cobra.Command{
		Use:   "build [target]",
		Short: "Compile a slides or docs Artifact from src/",
		Args:  cobra.MaximumNArgs(1),
	}
	projectFlag(cmd)
	cmd.Flags().StringVar(&output, "output", "", "Write compiled HTML to another path")
	cmd.Flags().StringVar(&theme, "theme", "", "Apply a user Theme")
	cmd.Flags().BoolVar(&noTheme, "no-theme", false, "Remove the user Theme snapshot")
	cmd.MarkFlagsMutuallyExclusive("theme", "no-theme")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		t, err := o.selectTarget(cmd.Context(), actionBuild, args, project)
		if err != nil {
			return err
		}
		if t.Project == nil {
			return fmt.Errorf("build requires a managed slides or docs project; run \"blueprint init --slides\" or \"blueprint init --docs\" first")
		}
		return o.buildArtifact(cmd.Context(), t.Project.Root, t.Project.Manifest.Kind, output, theme, noTheme)
	}
	return cmd
}

func (o Options) initArtifact(ctx context.Context, kind catalog.Kind, dir, theme string, noTheme bool) (resultErr error) {
	h, ok := catalog.Lookup(kind)
	if !ok {
		return fmt.Errorf("unknown kind %q", kind)
	}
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
		if kind != catalog.KindPage {
			return fmt.Errorf("--slides and --docs require a project directory, not an .svg file")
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
	existing, err := workspace.ReadManifest(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if existing != nil && existing.Deployment != nil && existing.Deployment.Credentials != nil {
		return fmt.Errorf("legacy deployment credentials must be migrated before updating the project (run \"blueprint deploy\")")
	}
	if existing != nil && existing.Kind != kind {
		return fmt.Errorf("%s: kind is %s, not %s", workspace.ManifestFilename, existing.Kind, kind)
	}
	if kind == catalog.KindPage {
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
	}
	if h.Spec().Compilable {
		entryPath := filepath.Join(dir, "index.html")
		if err := guardOwnedBuildOutput(entryPath, kind); err != nil {
			return fmt.Errorf("refusing to initialize %s: %w", kind, err)
		}
	}
	if existing == nil && kind == catalog.KindPage && theme == "" {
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
	plan, err := themes.ResolveThemePlanIn(o.CWD, dir, kind, theme, noTheme)
	if err != nil {
		return err
	}
	if plan.ValidatedTheme == nil && plan.TokenCSS != "" {
		if theme != "" {
			return fmt.Errorf("legacy token theme %q has no THEME.md snapshot for init; pass --theme %s to \"blueprint build\" or set \"theme\" in src config", theme, theme)
		}
		plan.AnnouncedThemeID = ""
		plan.RemoveSnapshot = false
	}
	hasManagedAssets := existing != nil && existing.Theme != nil && len(existing.Theme.Assets) > 0
	if kind == catalog.KindPage && (plan.ValidatedTheme != nil || (plan.RemoveSnapshot && hasManagedAssets)) {
		var previousTheme *workspace.ThemeRef
		if existing != nil {
			previousTheme = existing.Theme
		}
		if err := themes.CheckManagedAssets(dir, previousTheme); err != nil {
			return err
		}
		if plan.RemoveSnapshot {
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
	initRes, err := h.Init(catalog.BuildContext{
		Context:     ctx,
		ProjectRoot: dir,
		WorkingDir:  o.CWD,
		ThemeID:     plan.AnnouncedThemeID,
		NoTheme:     noTheme,
		Version:     version.Version,
	})
	if err != nil {
		return err
	}
	if kind == catalog.KindPage && plan.ValidatedTheme != nil {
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
		custom, err := assets.OpenFile("custom.css", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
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
	if _, err := workspace.RecordProject(dir, kind, initRes.EntryPath, version.Version, workspace.RecordOptions{
		Theme:      plan.ThemeRecord,
		ClearTheme: plan.RemoveSnapshot,
	}); err != nil {
		return err
	}
	workspace.IndexProjectPath(dir)

	if plan.SkippedDefaultID != "" {
		fmt.Fprintf(o.Err, "Skipped default theme %s (does not apply to %s)\n", tui.Line(plan.SkippedDefaultID), kind)
	}
	if plan.AnnouncedThemeID != "" {
		fmt.Fprintln(o.Out, "Using theme:", tui.Line(plan.AnnouncedThemeID))
	}
	if initRes.Adopted {
		fmt.Fprintf(o.Out, "Adopted existing %s %s\n", kind, tui.Line(initRes.EntryPath))
	} else {
		fmt.Fprintf(o.Out, "Scaffolded %s %s\n", kind, tui.Line(dir))
	}
	if h.Spec().Compilable {
		fmt.Fprintf(o.Out, "Build with: blueprint build %q\n", tui.Line(dir))
	} else {
		fmt.Fprintf(o.Out, "Preview with: blueprint preview %q\n", tui.Line(initRes.EntryPath))
	}
	return nil
}

func (o Options) adoptSVGArtifact(ctx context.Context, dir, svgRel, theme string, noTheme bool) error {
	if theme != "" {
		return fmt.Errorf("SVG diagram Artifacts do not use user Theme snapshots; omit --theme")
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
	if existing != nil && existing.Kind != catalog.KindPage {
		return fmt.Errorf("%s: kind is %s, not %s", workspace.ManifestFilename, existing.Kind, catalog.KindPage)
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
	if _, err := workspace.RecordProject(dir, catalog.KindPage, entryAbs, version.Version, workspace.RecordOptions{
		ClearTheme: noTheme,
	}); err != nil {
		return err
	}
	workspace.IndexProjectPath(dir)
	fmt.Fprintf(o.Out, "Adopted existing %s %s\n", catalog.KindPage, tui.Line(entryAbs))
	fmt.Fprintf(o.Out, "Preview with: blueprint preview %q\n", tui.Line(entryAbs))
	return nil
}

func (o Options) buildArtifact(ctx context.Context, dir string, kind catalog.Kind, output, theme string, noTheme bool) (resultErr error) {
	h, ok := catalog.Lookup(kind)
	if !ok {
		return fmt.Errorf("unknown kind %q", kind)
	}
	if !h.Spec().Compilable {
		return fmt.Errorf("%s projects have no build step; edit index.html directly", kind)
	}
	if theme != "" && noTheme {
		return fmt.Errorf("use --theme or --no-theme, not both")
	}
	dir, err := filepath.EvalSymlinks(dir)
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
	var createdOutputDir string
	targetOutput := filepath.Join(dir, "index.html")
	if output != "" {
		var err error
		targetOutput, createdOutputDir, err = o.validateOutputFileTracked(dir, output)
		if err != nil {
			return err
		}
		defer func() {
			if resultErr != nil && createdOutputDir != "" {
				resultErr = errors.Join(resultErr, os.RemoveAll(createdOutputDir))
			}
		}()
	}
	if relOut, relErr := filepath.Rel(dir, targetOutput); relErr == nil && filepath.IsLocal(relOut) && existing != nil && existing.Entry != "" {
		existingEntry, err := validateManagedEntryPath(dir, existing.Entry)
		if err != nil {
			return err
		}
		if existingEntry != targetOutput {
			if err := guardOwnedBuildOutput(existingEntry, kind); err != nil {
				return err
			}
		}
	}
	if err := guardOwnedBuildOutput(targetOutput, kind); err != nil {
		return err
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
	hasLegacyCreds := existing != nil && existing.Deployment != nil && existing.Deployment.Credentials != nil
	planTheme := theme
	legacyFallbackID := ""
	if planTheme == "" && !noTheme && !hasLegacyCreds && (existing == nil || existing.Theme == nil) {
		if cfgTheme := readCompilableConfigTheme(dir, kind); cfgTheme != "" {
			if _, loadErr := themes.LoadScopedTheme(themes.ProjectScopeForTarget(o.CWD, dir), cfgTheme); loadErr == nil {
				planTheme = cfgTheme
			} else if errors.Is(loadErr, fs.ErrNotExist) {
				if _, ok := themes.LegacyTokenCSS(cfgTheme); ok {
					legacyFallbackID = cfgTheme
				}
			}
		}
	}
	plan, err := themes.ResolveThemePlanIn(o.CWD, dir, kind, planTheme, noTheme)
	if err != nil {
		return err
	}
	if plan.ValidatedTheme == nil && plan.TokenCSS != "" && plan.AnnouncedThemeID != "" {
		legacyFallbackID = plan.AnnouncedThemeID
	}
	if hasLegacyCreds {
		relTarget, relTargetErr := filepath.Rel(dir, targetOutput)
		entryChanged := relTargetErr == nil && filepath.IsLocal(relTarget) && filepath.ToSlash(relTarget) != existing.Entry
		if plan.RemoveSnapshot || plan.ValidatedTheme != nil || entryChanged {
			return fmt.Errorf("legacy deployment credentials must be migrated before changing project theme or entry (run \"blueprint deploy\")")
		}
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
	resolvedOutput := ""
	if output != "" {
		resolvedOutput = targetOutput
	}
	entry, err := h.Build(catalog.BuildContext{
		Context:     ctx,
		ProjectRoot: dir,
		WorkingDir:  o.CWD,
		OutputPath:  resolvedOutput,
		ThemeID:     plan.AnnouncedThemeID,
		NoTheme:     noTheme,
		Version:     version.Version,
	})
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
		if !hasLegacyCreds {
			if _, err := workspace.RecordProject(dir, kind, entry, version.Version, workspace.RecordOptions{
				Theme:      plan.ThemeRecord,
				ClearTheme: plan.RemoveSnapshot,
			}); err != nil {
				return err
			}
		}
		workspace.IndexProjectPath(dir)
	}
	if err := h.Check(catalog.CheckContext{Context: ctx, ProjectRoot: dir, EntryPath: entry}); err != nil {
		return err
	}
	if !filepath.IsLocal(rel) {
		if err := state.restore(); err != nil {
			return err
		}
	}
	if legacyFallbackID != "" {
		fmt.Fprintf(o.Err, "Note: legacy theme %s provides base color tokens only; install a user Theme or add layout rules in src/style.css.\n", tui.Line(legacyFallbackID))
	}
	if plan.AnnouncedThemeID != "" {
		fmt.Fprintln(o.Out, "Using theme:", tui.Line(plan.AnnouncedThemeID))
	}
	fmt.Fprintln(o.Out, "Built", tui.Line(entry))
	fmt.Fprintf(o.Out, "Preview with: blueprint preview %q\n", tui.Line(entry))
	return nil
}

func readCompilableConfigTheme(dir string, kind catalog.Kind) string {
	root, err := workspace.OpenSafeRoot(dir)
	if err != nil {
		return ""
	}
	defer root.Close()
	var paths []string
	switch kind {
	case catalog.KindSlides:
		paths = []string{"src/slides.json"}
	case catalog.KindDocs:
		paths = []string{"src/docs.json", "src/archive.json"}
	default:
		return ""
	}
	for _, rel := range paths {
		raw, err := workspace.ReadRegularFile(root, filepath.FromSlash(rel), 256*1024)
		if err != nil {
			continue
		}
		var cfg struct {
			Theme string `json:"theme"`
		}
		if json.Unmarshal(raw, &cfg) != nil {
			return ""
		}
		return strings.TrimSpace(cfg.Theme)
	}
	return ""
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
