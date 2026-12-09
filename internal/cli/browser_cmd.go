package cli

import (
	"errors"
	"fmt"

	"github.com/samzong/blueprint/internal/render"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/spf13/cobra"
)

func browserCommand(o Options) *cobra.Command {
	var clear bool
	cmd := &cobra.Command{
		Use:    "browser [path]",
		Short:  "Show, set, or clear the headless Chromium browser for rendered checks",
		Args:   cobra.MaximumNArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, _ := cmd.Flags().GetBool("json")
			if clear {
				if len(args) != 0 {
					return fmt.Errorf("--clear does not accept a browser path")
				}
				if err := themes.ClearConfiguredBrowser(); err != nil {
					return err
				}
				info := render.ResolveBrowserInfo(nil)
				if asJSON {
					return printReport(cmd, info)
				}
				fmt.Fprintln(o.Out, "Cleared configured browser")
				return nil
			}
			if len(args) == 0 {
				info := render.ResolveBrowserInfo(nil)
				if asJSON {
					if err := printReport(cmd, info); err != nil {
						return err
					}
					if !info.Available {
						return errors.New(info.Error)
					}
					return nil
				}
				if !info.Available {
					return errors.New(info.Error)
				}
				fmt.Fprintf(o.Out, "%s (%s)\n", tui.Line(info.Browser), tui.Line(string(info.Source)))
				return nil
			}
			resolved, err := render.ValidateBrowserPath(args[0], o.CWD)
			if err != nil {
				return err
			}
			if err := themes.SetConfiguredBrowser(resolved); err != nil {
				return err
			}
			info := render.ResolveBrowserInfo(nil)
			if asJSON {
				return printReport(cmd, info)
			}
			fmt.Fprintln(o.Out, "Configured browser:", tui.Line(resolved))
			return nil
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "Clear the configured browser and use automatic discovery")
	return cmd
}
