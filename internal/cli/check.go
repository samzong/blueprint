package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/samzong/blueprint/presets/architecture"
	"github.com/spf13/cobra"
)

func checkTarget(ctx context.Context, t *target) error {
	if t.Project != nil {
		if t.Preset == nil {
			return retiredPresetError(string(t.Project.Manifest.Preset))
		}
		if err := workspace.AssertSafeSiteDirectory(t.Project.Root); err != nil {
			return err
		}
		if err := themes.VerifySnapshot(t.Project.Root, t.Project.Manifest.Theme); err != nil {
			return err
		}
		if t.Project.Manifest.Preset != catalog.PresetHTML && isPre04CreatedWith(t.Project.Manifest.CreatedWith) {
			raw, err := readProjectRegularFile(t.Project.Root, t.Project.Manifest.Entry, delivery.MaxStaticAssetBytes)
			if err == nil {
				if stamp := htmlkit.InspectBuildStamp(raw); !stamp.Present {
					return checkLegacyPreservedProject(t, raw)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return t.Preset.Check(catalog.CheckContext{Context: ctx, ProjectRoot: t.Project.Root, EntryPath: t.Entry})
	}
	if t.Directory {
		if err := workspace.AssertSafeSiteDirectory(t.Path); err != nil {
			return err
		}
	}
	data, err := readTargetHTML(t.Entry)
	if err != nil {
		return err
	}
	_, err = htmlkit.CheckExternalHTML(t.Entry, data, true)
	return err
}

func readTargetHTML(entry string) ([]byte, error) {
	root, err := workspace.OpenSafeRoot(filepath.Dir(entry))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.ReadRegularFile(root, filepath.Base(entry), 0)
}

func checkCommand(o Options) *cobra.Command {
	cmd := &cobra.Command{Use: "check [target]", Short: "Validate an Artifact or HTML file", Args: cobra.MaximumNArgs(1), Hidden: true}
	projectFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		t, err := o.selectTarget(cmd.Context(), actionCheck, args, project)
		if err != nil {
			return err
		}
		if err := checkTarget(cmd.Context(), t); err != nil {
			return err
		}
		if t.Project == nil {
			data, err := readTargetHTML(t.Entry)
			if err != nil {
				return err
			}
			if err := htmlkit.CheckDocumentBasics(t.Entry, data); err != nil {
				return err
			}
		}
		fmt.Fprintln(o.Out, "Checked", tui.Line(t.Entry))
		return nil
	}
	return cmd
}

func exportCommand(o Options) *cobra.Command {
	var format, output string
	cmd := &cobra.Command{Use: "export [target]", Short: "Export an architecture diagram as SVG or PNG", Args: cobra.MaximumNArgs(1), Hidden: true}
	projectFlag(cmd)
	cmd.Flags().StringVar(&format, "format", "svg", "Export format: svg or png")
	cmd.Flags().StringVar(&output, "output", "", "Export path")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		t, err := o.selectTarget(cmd.Context(), actionExport, args, project)
		if err != nil {
			return err
		}
		path := t.Path
		if t.Project != nil {
			if t.Project.Manifest.Preset != catalog.PresetArchitecture {
				return fmt.Errorf("export requires an architecture Artifact")
			}
			if err := checkTarget(cmd.Context(), t); err != nil {
				return err
			}
			path = t.Project.Root
		}
		out := output
		if out != "" {
			root := filepath.Dir(t.Path)
			if t.Directory {
				root = t.Path
			}
			out, err = o.validateOutputFile(root, out)
			if err != nil {
				return err
			}
		}
		exported, err := architecture.ExportDiagram(cmd.Context(), path, strings.ToLower(format), out)
		if err != nil {
			return err
		}
		fmt.Fprintln(o.Out, "Exported", tui.Line(exported))
		return nil
	}
	return cmd
}
