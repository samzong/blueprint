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
	"github.com/samzong/blueprint/internal/diagram"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/llmskit"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/samzong/blueprint/presets/archive"
	"github.com/spf13/cobra"
)

func checkTarget(ctx context.Context, t *target) error {
	_, err := checkTargetWithStatus(ctx, t)
	return err
}

func checkTargetWithStatus(ctx context.Context, t *target) (string, error) {
	if t.Project != nil {
		if err := workspace.AssertSafeSiteDirectory(t.Project.Root); err != nil {
			return "", err
		}
		if err := themes.VerifySnapshot(t.Project.Root, t.Project.Manifest.Theme); err != nil {
			return "", err
		}
		siteRoot, entryRel, entryAbs, err := workspace.ResolveEffectiveSite(t.Project.Root, &t.Project.Manifest)
		if err != nil {
			return "", err
		}
		if _, err := validateManagedEntryPath(siteRoot, entryRel); err != nil {
			return "", err
		}
		raw, exists, owned, stamp, err := inspectEntryOwnership(entryAbs, t.Project.Manifest.Kind)
		if err != nil {
			return "", err
		}
		if !exists {
			if t.Handler != nil && t.Handler.Spec().Compilable {
				return "", fmt.Errorf("not built: %s does not exist; run \"blueprint build\"", t.Project.Manifest.Entry)
			}
			return "", fmt.Errorf("%s: entry file not found", entryAbs)
		}
		if strings.EqualFold(filepath.Ext(entryAbs), ".svg") {
			if _, err := diagram.CheckFile(ctx, entryAbs); err != nil {
				return "", err
			}
			if err := checkPresentCompanions(entryAbs, siteRoot, nil); err != nil {
				return "", err
			}
			return "ok", nil
		}
		if t.Project.Manifest.Kind == catalog.KindPage {
			if err := checkPreservedProject(t, siteRoot, entryAbs, raw); err != nil {
				return "", err
			}
			return "ok", nil
		}
		if !owned {
			if stamp.Present && !stamp.Intact {
				return "", fmt.Errorf("%s: build stamp does not match file content", t.Project.Manifest.Entry)
			}
			if err := checkPreservedProject(t, siteRoot, entryAbs, raw); err != nil {
				return "", err
			}
			return "preserved", nil
		}
		if t.Handler != nil {
			currentHash, hashErr := t.Handler.SourceHash(t.Project.Root)
			if hashErr != nil {
				return "", hashErr
			}
			if currentHash != "" && stamp.SourceHash != currentHash {
				return "", fmt.Errorf("stale build: src/ changed since %s was built; run \"blueprint build\"", t.Project.Manifest.Entry)
			}
			if err := t.Handler.Check(catalog.CheckContext{Context: ctx, ProjectRoot: t.Project.Root, EntryPath: entryAbs, HTML: raw}); err != nil {
				return "", err
			}
		}
		return "fresh", nil
	}
	if t.Kind == kindSVG {
		if t.Directory {
			if err := workspace.AssertSafeSiteDirectory(t.Path); err != nil {
				return "", err
			}
		}
		if _, err := diagram.CheckFile(ctx, t.Entry); err != nil {
			return "", err
		}
		return "ok", nil
	}
	if t.Kind == kindMarkdown {
		dir := t.Path
		if !t.Directory {
			dir = filepath.Dir(t.Path)
		}
		if err := workspace.AssertSafeSiteDirectory(dir); err != nil {
			return "", err
		}
		tmp, err := os.MkdirTemp("", "blueprint-check-md-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		if _, err := archive.StageMarkdown(ctx, t.Path, tmp); err != nil {
			return "", err
		}
		return "ok", nil
	}
	if t.Directory {
		if err := workspace.AssertSafeSiteDirectory(t.Path); err != nil {
			return "", err
		}
	}
	data, err := readTargetHTML(t.Entry)
	if err != nil {
		return "", err
	}
	if _, err := htmlkit.CheckExternalHTML(t.Entry, data, true); err != nil {
		return "", err
	}
	return "ok", nil
}

func readTargetHTML(entry string) ([]byte, error) {
	root, err := workspace.OpenSafeRoot(filepath.Dir(entry))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.ReadRegularFile(root, filepath.Base(entry), 0)
}

type checkReport struct {
	Pass   bool   `json:"pass"`
	Kind   string `json:"kind,omitempty"`
	Entry  string `json:"entry"`
	Status string `json:"status"`
}

func checkCommand(o Options) *cobra.Command {
	cmd := &cobra.Command{Use: "check [target]", Short: "Validate an Artifact, HTML page, Markdown docs, or SVG diagram", Args: cobra.MaximumNArgs(1)}
	projectFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		asJSON, _ := cmd.Flags().GetBool("json")
		t, err := o.selectTarget(cmd.Context(), actionCheck, args, project)
		if err != nil {
			return err
		}
		status, err := checkTargetWithStatus(cmd.Context(), t)
		if err != nil {
			return err
		}
		if t.Project == nil && t.Kind == kindHTML {
			data, err := readTargetHTML(t.Entry)
			if err != nil {
				return err
			}
			if err := htmlkit.CheckDocumentBasics(t.Entry, data); err != nil {
				return err
			}
		}
		if asJSON {
			kindStr := "html"
			if t.Project != nil {
				kindStr = string(t.Project.Manifest.Kind)
			} else if t.Kind == kindMarkdown {
				kindStr = "markdown"
			} else if t.Kind == kindSVG {
				kindStr = "svg"
			}
			return printReport(cmd, checkReport{
				Pass:   true,
				Kind:   kindStr,
				Entry:  t.Entry,
				Status: status,
			})
		}
		if status == "preserved" {
			fmt.Fprintf(o.Out, "Checked %s (preserved)\n", tui.Line(t.Entry))
		} else {
			fmt.Fprintln(o.Out, "Checked", tui.Line(t.Entry))
		}
		return nil
	}
	return cmd
}

func exportCommand(o Options) *cobra.Command {
	var format, output string
	cmd := &cobra.Command{Use: "export [target]", Short: "Export a Blueprint Artifact or SVG diagram as SVG, PNG, or llms.txt", Args: cobra.MaximumNArgs(1)}
	projectFlag(cmd)
	cmd.Flags().StringVar(&format, "format", "svg", "Export format: svg, png, or llms")
	cmd.Flags().StringVar(&output, "output", "", "Export path")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		t, err := o.selectTarget(cmd.Context(), actionExport, args, project)
		if err != nil {
			return err
		}
		if t.Directory {
			if err := workspace.AssertSafeSiteDirectory(t.Path); err != nil {
				return err
			}
		}
		normalizedFormat := strings.ToLower(strings.TrimSpace(format))
		switch normalizedFormat {
		case "llms":
			exported, err := o.exportLLMs(cmd.Context(), t, output)
			if err != nil {
				return err
			}
			fmt.Fprintln(o.Out, "Exported", tui.Line(exported))
			return nil
		case "svg", "png":
		default:
			return fmt.Errorf("unsupported export format %q: expected svg, png, or llms", format)
		}
		targetPath := t.Path
		if t.Project != nil {
			targetPath = t.Project.Root
		} else if t.Kind == kindSVG {
			if _, err := diagram.CheckFile(cmd.Context(), t.Entry); err != nil {
				return err
			}
			targetPath = t.Entry
		}
		out := output
		if out != "" {
			root := filepath.Dir(targetPath)
			if info, statErr := os.Stat(targetPath); statErr == nil && info.IsDir() {
				root = targetPath
			}
			out, err = o.validateOutputFile(root, out)
			if err != nil {
				return err
			}
		}
		exported, err := diagram.Export(cmd.Context(), targetPath, normalizedFormat, out)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("export requires a Blueprint diagram .svg file or directory containing src/diagram.svg")
			}
			return err
		}
		fmt.Fprintln(o.Out, "Exported", tui.Line(exported))
		return nil
	}
	return cmd
}

func (o Options) exportLLMs(ctx context.Context, t *target, output string) (string, error) {
	var (
		content        string
		defaultOut     string
		baseRoot       string
		protectedPaths []string
	)
	switch {
	case t.Project != nil:
		siteRoot, entryRel, entryAbs, err := workspace.ResolveEffectiveSite(t.Project.Root, &t.Project.Manifest)
		if err != nil {
			return "", err
		}
		if _, err := validateManagedEntryPath(siteRoot, entryRel); err != nil {
			return "", err
		}
		baseRoot = siteRoot
		defaultOut = filepath.Join(siteRoot, "llms.txt")
		protectedPaths = append(protectedPaths, entryAbs, filepath.Join(t.Project.Root, workspace.ManifestFilename))
		if strings.EqualFold(filepath.Ext(entryAbs), ".svg") {
			src, err := diagram.CheckFile(ctx, entryAbs)
			if err != nil {
				return "", err
			}
			content, err = llmskit.FromSVG(src.Title, []byte(src.SVG))
			if err != nil {
				return "", err
			}
		} else if t.Project.Manifest.Kind == catalog.KindDocs || t.Project.Manifest.Kind == catalog.KindSlides {
			data, rerr := readProjectRegularFile(siteRoot, "llms.txt", delivery.MaxStaticAssetBytes)
			if rerr == nil {
				if verr := llmskit.ValidateCompanion("llms.txt", data); verr != nil {
					return "", verr
				}
				content = string(data)
			} else if errors.Is(rerr, os.ErrNotExist) {
				raw, exists, _, _, inspectErr := inspectEntryOwnership(entryAbs, t.Project.Manifest.Kind)
				if inspectErr != nil {
					return "", inspectErr
				}
				if !exists {
					return "", fmt.Errorf("not built: %s does not exist; run \"blueprint build\" first", t.Project.Manifest.Entry)
				}
				content, err = llmskit.FromHTML(t.Project.Manifest.Name, raw)
				if err != nil {
					return "", err
				}
			} else {
				return "", rerr
			}
		} else {
			raw, err := readTargetHTML(entryAbs)
			if err != nil {
				return "", err
			}
			content, err = llmskit.FromHTML(t.Project.Manifest.Name, raw)
			if err != nil {
				return "", err
			}
		}
	case t.Kind == kindSVG:
		src, err := diagram.CheckFile(ctx, t.Entry)
		if err != nil {
			return "", err
		}
		protectedPaths = append(protectedPaths, t.Entry)
		content, err = llmskit.FromSVG(src.Title, []byte(src.SVG))
		if err != nil {
			return "", err
		}
		if t.Directory {
			baseRoot = t.Path
			defaultOut = filepath.Join(t.Path, "llms.txt")
		} else {
			baseRoot = filepath.Dir(t.Entry)
			defaultOut = strings.TrimSuffix(t.Entry, filepath.Ext(t.Entry)) + ".llms.txt"
		}
	case t.Kind == kindMarkdown:
		dir := t.Path
		if !t.Directory {
			dir = filepath.Dir(t.Path)
			protectedPaths = append(protectedPaths, t.Entry)
		}
		if err := workspace.AssertSafeSiteDirectory(dir); err != nil {
			return "", err
		}
		tmp, err := os.MkdirTemp("", "blueprint-export-llms-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		if _, err := archive.StageMarkdown(ctx, t.Path, tmp); err != nil {
			return "", err
		}
		data, err := readProjectRegularFile(tmp, "llms.txt", delivery.MaxStaticAssetBytes)
		if err != nil {
			return "", err
		}
		content = string(data)
		if t.Directory {
			baseRoot = t.Path
			defaultOut = filepath.Join(t.Path, "llms.txt")
		} else {
			baseRoot = filepath.Dir(t.Entry)
			defaultOut = strings.TrimSuffix(t.Entry, filepath.Ext(t.Entry)) + ".llms.txt"
		}
	default:
		raw, err := readTargetHTML(t.Entry)
		if err != nil {
			return "", err
		}
		protectedPaths = append(protectedPaths, t.Entry)
		fallback := strings.TrimSuffix(filepath.Base(t.Entry), filepath.Ext(t.Entry))
		content, err = llmskit.FromHTML(fallback, raw)
		if err != nil {
			return "", err
		}
		if t.Directory {
			baseRoot = t.Path
			defaultOut = filepath.Join(t.Path, "llms.txt")
		} else {
			baseRoot = filepath.Dir(t.Entry)
			defaultOut = strings.TrimSuffix(t.Entry, filepath.Ext(t.Entry)) + ".llms.txt"
		}
	}

	if err := llmskit.ValidateCompanion("llms.txt", []byte(content)); err != nil {
		return "", err
	}
	outPath := defaultOut
	if output != "" {
		var err error
		outPath, err = o.validateOutputFile(baseRoot, output)
		if err != nil {
			return "", err
		}
	} else if info, lerr := os.Lstat(outPath); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("output must not be a symbolic link: %s", outPath)
	}
	if err := assertNotOverwritingProtected(outPath, protectedPaths, t.Project); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return "", err
	}
	outRoot, err := workspace.OpenSafeRoot(filepath.Dir(outPath))
	if err != nil {
		return "", err
	}
	defer outRoot.Close()
	if err := workspace.AtomicWrite(outRoot, filepath.Base(outPath), []byte(content), 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

func assertNotOverwritingProtected(outPath string, protected []string, project *workspace.FoundProject) error {
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return err
	}
	outDirReal := filepath.Dir(absOut)
	if resolved, rerr := filepath.EvalSymlinks(outDirReal); rerr == nil {
		absOut = filepath.Join(resolved, filepath.Base(absOut))
	}
	outInfo, outStatErr := os.Stat(absOut)
	for _, p := range protected {
		if p == "" {
			continue
		}
		absP, perr := filepath.Abs(p)
		if perr != nil {
			continue
		}
		if resolved, rerr := filepath.EvalSymlinks(absP); rerr == nil {
			absP = resolved
		}
		if absOut == absP {
			return fmt.Errorf("refusing to overwrite source file %s; choose another --output path", filepath.Base(p))
		}
		if outStatErr == nil {
			if pInfo, serr := os.Stat(absP); serr == nil && os.SameFile(outInfo, pInfo) {
				return fmt.Errorf("refusing to overwrite source file %s; choose another --output path", filepath.Base(p))
			}
		}
	}
	if project != nil {
		srcDir := filepath.Join(project.Root, "src")
		if resolved, rerr := filepath.EvalSymlinks(srcDir); rerr == nil {
			srcDir = resolved
		}
		if rel, rerr := filepath.Rel(srcDir, absOut); rerr == nil && filepath.IsLocal(rel) {
			return fmt.Errorf("refusing to write export inside src/; choose another --output path")
		}
	}
	return nil
}
