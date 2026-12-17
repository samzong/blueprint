package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/charmbracelet/x/term"
	"github.com/samzong/blueprint/internal/palette"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/spf13/cobra"
)

func (o Options) termWidth() int {
	if f, ok := o.ttyOutput().(*os.File); ok {
		if w, _, err := term.GetSize(f.Fd()); err == nil && w > 0 {
			return w
		}
	}
	return 100
}

func printReport(cmd *cobra.Command, value any) error {
	encoder := json.NewEncoder(cmd.OutOrStdout())
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func listCommand(o Options) *cobra.Command {
	var root string
	var deployed, refresh bool
	cmd := &cobra.Command{Use: "list", Short: "List managed Artifacts", Args: cobra.NoArgs}
	cmd.Flags().StringVar(&root, "root", ".", "Directory to scan")
	cmd.Flags().BoolVar(&deployed, "deployed", false, "Show only deployed Artifacts")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "Force a full filesystem rescan")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		scanRoot := o.path(root)
		opts := workspace.ListOptions{Deployed: deployed}
		var projects []workspace.ProjectSummary
		var err error
		if !refresh {
			var ok bool
			projects, ok, err = workspace.ListProjectsIndexed(cmd.Context(), scanRoot, opts)
			if err != nil {
				return err
			}
			if !ok || len(projects) == 0 {
				projects, err = workspace.ListProjects(cmd.Context(), scanRoot, opts)
			}
		} else {
			projects, err = workspace.ListProjects(cmd.Context(), scanRoot, opts)
		}
		if err != nil {
			return err
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		if asJSON {
			return printReport(cmd, projects)
		}
		rows := tui.ProjectRows(scanRoot, projects)
		if o.Interactive {
			_, err := fmt.Fprint(o.Out, tui.RenderListTable(rows))
			return err
		}
		w := tabwriter.NewWriter(o.Out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ARTIFACT\tTHEME\tURL")
		for _, row := range rows {
			fmt.Fprintf(w, "%s\t%s\t%s\n", row.Label(), row.Theme, row.ListURL())
		}
		return w.Flush()
	}
	return cmd
}

func themeCommand(o Options) *cobra.Command {
	cmd := &cobra.Command{Use: "theme", Short: "Manage Themes", Args: cobra.NoArgs}
	list := &cobra.Command{Use: "list", Short: "List available Themes", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		entries, err := themes.ListThemes(o.CWD)
		if err != nil {
			return err
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		if asJSON {
			return printReport(cmd, entries)
		}
		rows := tui.ThemeRows(entries)
		_, isPlain := o.Out.(plainWriter)
		if o.Interactive && !isPlain {
			_, err := fmt.Fprint(o.Out, tui.RenderThemeTable(rows, o.termWidth()))
			return err
		}
		w := tabwriter.NewWriter(o.Out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "THEME\tVERSION\tDESCRIPTION")
		for _, row := range rows {
			fmt.Fprintf(w, "%s\t%s\t%s\n", row.Label(), row.Version, row.Detail)
		}
		return w.Flush()
	}}
	check := &cobra.Command{Use: "check [id|dir]", Short: "Validate available or local Themes", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		report, err := o.checkThemes(args)
		if err != nil {
			return err
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		if asJSON {
			if err := printReport(cmd, report); err != nil {
				return err
			}
		} else {
			for _, entry := range report.Themes {
				label := tui.Line(entry.ID)
				if entry.Scope == themes.ThemeScopeProject || entry.Scope == themes.ThemeScopeBuiltin {
					label += " (" + string(entry.Scope) + ")"
				}
				fmt.Fprintf(o.Out, "%s: valid=%t\n", label, entry.Valid)
				for _, failure := range entry.Failures {
					fmt.Fprintln(o.Out, "  "+tui.Line(failure))
				}
			}
		}
		if !report.Pass {
			return fmt.Errorf("Theme validation failed")
		}
		return nil
	}}
	var clear bool
	use := &cobra.Command{Use: "use [id]", Short: "Set or clear the default Theme", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if clear {
			if len(args) != 0 {
				return fmt.Errorf("--clear does not accept a Theme id")
			}
			if err := themes.ClearDefaultTheme(); err != nil {
				return err
			}
			fmt.Fprintln(o.Out, "Cleared default Theme")
			return nil
		}
		if len(args) != 1 {
			return fmt.Errorf("provide a Theme id or --clear")
		}
		theme, err := themes.SetDefaultThemeIn(o.CWD, args[0])
		if err != nil {
			return err
		}
		fmt.Fprintln(o.Out, "Using theme:", tui.Line(theme.ID))
		return nil
	}}
	use.Flags().BoolVar(&clear, "clear", false, "Clear the default Theme")
	var clearDir bool
	dir := &cobra.Command{Use: "dir [path]", Short: "Show, set, or reset the Themes directory", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		asJSON, _ := cmd.Flags().GetBool("json")
		if clearDir {
			if len(args) != 0 {
				return fmt.Errorf("--clear does not accept a directory path")
			}
			if err := themes.ClearThemesDir(); err != nil {
				return err
			}
			info, err := themes.ResolveThemesDirInfo()
			if err != nil {
				return err
			}
			if asJSON {
				return printReport(cmd, info)
			}
			fmt.Fprintln(o.Out, "Reset Themes directory:", tui.Line(themes.DefaultThemesDir()))
			return nil
		}
		if len(args) == 0 {
			info, err := themes.ResolveThemesDirInfo()
			if err != nil {
				return err
			}
			if asJSON {
				return printReport(cmd, info)
			}
			fmt.Fprintln(o.Out, tui.Line(info.Directory))
			return nil
		}
		target, err := themes.ExpandThemesPath(args[0], o.CWD)
		if err != nil {
			return err
		}
		saved, err := themes.SetThemesDir(target)
		if err != nil {
			return err
		}
		info, err := themes.ResolveThemesDirInfo()
		if err != nil {
			return err
		}
		if asJSON {
			return printReport(cmd, info)
		}
		fmt.Fprintln(o.Out, "Themes directory:", tui.Line(saved))
		return nil
	}}
	dir.Flags().BoolVar(&clearDir, "clear", false, "Reset the Themes directory to the default location")
	cmd.AddCommand(list, check, use, dir, themeInitCommand(o), themeSyncCommand(o), themePackCommand(o), themeInstallCommand(o))
	return cmd
}

func paletteCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "palette", Short: "Check palette accessibility", Hidden: true}
	var mode, kind, surface string
	check := &cobra.Command{Use: "check <hex,...>", Short: "Check color separation and contrast", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		colors := strings.Split(args[0], ",")
		for i := range colors {
			colors[i] = strings.TrimSpace(colors[i])
		}
		report, err := palette.CheckPalette(colors, palette.Mode(mode), palette.Kind(kind), surface)
		if err != nil {
			return err
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		if asJSON {
			if err := printReport(cmd, report); err != nil {
				return err
			}
		} else {
			fmt.Fprintf(cmd.OutOrStdout(), "Palette pass: %t\n", report.Pass)
			for _, failure := range report.Failures {
				fmt.Fprintln(cmd.OutOrStdout(), failure)
			}
		}
		if !report.Pass {
			return fmt.Errorf("palette validation failed")
		}
		return nil
	}}
	check.Flags().StringVar(&mode, "mode", "light", "Surface mode: light or dark")
	check.Flags().StringVar(&kind, "kind", "categorical", "Palette role")
	check.Flags().StringVar(&surface, "surface", "", "Surface color")
	cmd.AddCommand(check)
	return cmd
}
