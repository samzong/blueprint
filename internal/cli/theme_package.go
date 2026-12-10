package cli

import (
	"fmt"

	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/spf13/cobra"
)

func themePackCommand(o Options) *cobra.Command {
	var output string
	cmd := &cobra.Command{Use: "pack [src-dir]", Short: "Pack a validated Theme Kit into a deterministic .bptheme file", Args: cobra.MaximumNArgs(1)}
	cmd.Flags().StringVarP(&output, "output", "o", "", "Write the package to this .bptheme file")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		source := "."
		if len(args) > 0 {
			source = args[0]
		}
		target := output
		if target != "" {
			target = o.path(target)
		}
		result, err := themes.Pack(o.path(source), target)
		if err != nil {
			return err
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		if asJSON {
			return printReport(cmd, result)
		}
		fmt.Fprintln(o.Out, "Packed Theme:", tui.Line(result.File))
		return nil
	}
	return cmd
}

func themeInstallCommand(o Options) *cobra.Command {
	var force, project bool
	cmd := &cobra.Command{Use: "install <file.bptheme|url.bptheme|src-dir>", Short: "Install a validated Theme Kit", Args: cobra.ExactArgs(1)}
	cmd.Flags().BoolVar(&force, "force", false, "Replace an existing installed Theme")
	cmd.Flags().BoolVar(&project, "project", false, "Install into .blueprint/themes in the current directory")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		source := args[0]
		if !themes.IsURLSource(source) {
			source = o.path(source)
		}
		var result *themes.PackageResult
		var err error
		if project {
			result, err = themes.InstallProjectContext(cmd.Context(), o.HTTPClient, o.CWD, source, force)
		} else {
			result, err = themes.InstallContext(cmd.Context(), o.HTTPClient, source, force)
		}
		if err != nil {
			return err
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		if asJSON {
			return printReport(cmd, result)
		}
		fmt.Fprintln(o.Out, "Installed Theme:", tui.Line(result.Directory))
		return nil
	}
	return cmd
}
