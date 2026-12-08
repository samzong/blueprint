package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/spf13/cobra"
)

func themeInitCommand(o Options) *cobra.Command {
	var kind, mode string
	cmd := &cobra.Command{Use: "init <id|dir>", Short: "Create a local Theme Kit", Args: cobra.ExactArgs(1)}
	cmd.Flags().StringVar(&kind, "kind", "", "Limit the Theme to page, slides, or docs")
	cmd.Flags().StringVar(&mode, "mode", "light", "Palette mode: light, dark, or both")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		theme, err := themes.Init(o.path(strings.ReplaceAll(args[0], "\\", "/")), catalog.Kind(kind), themes.ThemeMode(mode))
		if err != nil {
			return err
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		if asJSON {
			return printReport(cmd, theme)
		}
		fmt.Fprintln(o.Out, "Created Theme Kit:", tui.Line(theme.Directory))
		return nil
	}
	return cmd
}

func (o Options) checkThemes(args []string) (*themes.ThemeCheckReport, error) {
	if len(args) == 0 {
		return themes.CheckUserThemes()
	}
	arg := args[0]
	local := strings.ContainsAny(arg, "/\\") || strings.HasPrefix(arg, ".")
	if !local {
		if err := themes.AssertValidThemeID(arg); err != nil {
			return nil, err
		}
		if _, err := os.Lstat(filepath.Join(themes.ThemesRootDir(), arg)); err == nil || !os.IsNotExist(err) {
			return themes.CheckUserThemes(arg)
		}
		if info, err := os.Lstat(o.path(arg)); err == nil && info.IsDir() {
			local = true
		}
	}
	if !local {
		return themes.CheckUserThemes(arg)
	}
	dir := o.path(strings.ReplaceAll(arg, "\\", "/"))
	evaluation := themes.EvaluateThemeDirectory(dir, filepath.Base(dir))
	return &themes.ThemeCheckReport{Pass: evaluation.Check.Valid, Themes: []themes.ThemeCheckEntry{evaluation.Check}}, nil
}

func themeSyncCommand(o Options) *cobra.Command {
	cmd := &cobra.Command{Use: "sync [target]", Short: "Update a project Theme without changing project files", Args: cobra.MaximumNArgs(1)}
	projectFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		target, err := o.selectTarget(cmd.Context(), "Sync Theme", args, project)
		if err != nil {
			return err
		}
		if target.Project == nil {
			return fmt.Errorf("theme sync requires a managed Artifact")
		}
		ref, err := themes.Sync(target.Project.Root)
		if err != nil {
			return err
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		if asJSON {
			return printReport(cmd, ref)
		}
		fmt.Fprintln(o.Out, "Synced Theme:", tui.Line(ref.ID))
		if target.Project.Manifest.Kind != catalog.KindPage {
			fmt.Fprintf(o.Out, "Build with: blueprint build %q\n", tui.Line(target.Project.Root))
		}
		return nil
	}
	return cmd
}
