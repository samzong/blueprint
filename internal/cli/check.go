package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/diagram"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/markdown"
	"github.com/samzong/blueprint/internal/render"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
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
		siteRoot, entryRel, entryAbs, err := workspace.ResolveEffectiveSite(t.Project.Root, &t.Project.Manifest)
		if err != nil {
			return "", err
		}
		if _, err := validateManagedEntryPath(siteRoot, entryRel); err != nil {
			return "", err
		}
		raw, exists, err := readManagedEntryFile(entryAbs)
		if err != nil {
			return "", err
		}
		if !exists {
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
		if err := checkManagedHTMLProject(siteRoot, entryAbs, raw); err != nil {
			return "", err
		}
		return "ok", nil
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
		if _, err := markdown.StageMarkdown(ctx, t.Path, tmp); err != nil {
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
	Pass                bool                    `json:"pass"`
	Format              string                  `json:"format,omitempty"`
	Entry               string                  `json:"entry"`
	Status              string                  `json:"status"`
	Rendered            string                  `json:"rendered"`
	Browser             string                  `json:"browser,omitempty"`
	ThemeInvariants     string                  `json:"themeInvariants,omitempty"`
	Diagnostics         []render.Diagnostic     `json:"diagnostics,omitempty"`
	Unverified          []render.UnverifiedItem `json:"unverified,omitempty"`
	SkippedExternalURLs []string                `json:"skippedExternalUrls,omitempty"`
}

func targetFormatString(t *target) string {
	switch t.Kind {
	case kindSVG:
		return "svg"
	case kindMarkdown:
		return "markdown"
	default:
		return "html"
	}
}

func prepareRenderedTarget(ctx context.Context, t *target, timeout time.Duration) (render.TargetSpec, func(), error) {
	var activeTheme *themes.ValidatedTheme
	var themeUnavailable string
	if t.Project != nil && t.Project.Manifest.Theme != nil {
		activeTheme, themeUnavailable = themes.LoadAppliedTheme("", t.Project.Root, t.Project.Manifest.Theme)
	}

	formatStr := targetFormatString(t)
	if t.Project != nil || t.Kind == kindSVG || t.Kind == kindMarkdown || !t.Directory {
		tmpDir, err := os.MkdirTemp("", "blueprint-check-rendered-")
		if err != nil {
			return render.TargetSpec{}, nil, err
		}
		cleanup := func() { _ = os.RemoveAll(tmpDir) }
		var site delivery.SiteOutput
		if t.Project == nil && !t.Directory && t.Kind == kindHTML {
			raw, readErr := readTargetHTML(t.Entry)
			if readErr != nil {
				cleanup()
				return render.TargetSpec{}, nil, readErr
			}
			localAssets, checkErr := htmlkit.CheckExternalHTML(t.Entry, raw, true)
			if checkErr != nil {
				cleanup()
				return render.TargetSpec{}, nil, checkErr
			}
			if len(localAssets) > 0 {
				cleanup()
				parentDir := filepath.Dir(t.Entry)
				if err := workspace.AssertSafeSiteDirectory(parentDir); err != nil {
					return render.TargetSpec{}, nil, err
				}
				return render.TargetSpec{
					Format:           formatStr,
					RootDir:          parentDir,
					EntryFile:        t.Entry,
					Theme:            activeTheme,
					ThemeUnavailable: themeUnavailable,
					Timeout:          timeout,
				}, func() {}, nil
			}
			if _, stageErr := delivery.StageSingleFile(t.Entry, tmpDir, false); stageErr != nil {
				cleanup()
				return render.TargetSpec{}, nil, stageErr
			}
			site = delivery.SiteOutput{RootDir: tmpDir, EntryFile: filepath.Join(tmpDir, "index.html")}
		} else {
			site, err = stageTarget(ctx, t, tmpDir)
			if err != nil {
				cleanup()
				return render.TargetSpec{}, nil, err
			}
		}
		return render.TargetSpec{
			Format:           formatStr,
			RootDir:          site.RootDir,
			EntryFile:        site.EntryFile,
			Theme:            activeTheme,
			ThemeUnavailable: themeUnavailable,
			Timeout:          timeout,
		}, cleanup, nil
	}

	return render.TargetSpec{
		Format:           formatStr,
		RootDir:          t.Path,
		EntryFile:        t.Entry,
		Theme:            activeTheme,
		ThemeUnavailable: themeUnavailable,
		Timeout:          timeout,
	}, func() {}, nil
}

func checkCommand(o Options) *cobra.Command {
	var rendered bool
	var timeout time.Duration
	cmd := &cobra.Command{Use: "check [target]", Short: "Validate an Artifact, HTML page, Markdown docs, or SVG diagram", Args: cobra.MaximumNArgs(1)}
	projectFlag(cmd)
	cmd.Flags().BoolVar(&rendered, "rendered", false, "Render in a local headless Chromium browser and validate layout, contrast, SVG geometry, and runtime health")
	cmd.Flags().DurationVar(&timeout, "timeout", 45*time.Second, "Timeout for rendered validation")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		asJSON, _ := cmd.Flags().GetBool("json")
		t, err := o.selectTarget(cmd.Context(), actionCheck, args, project)
		if err != nil {
			return err
		}
		status, err := checkTargetWithStatus(cmd.Context(), t)
		if err == nil && t.Project == nil && t.Kind == kindHTML {
			data, readErr := readTargetHTML(t.Entry)
			if readErr != nil {
				err = readErr
			} else {
				err = htmlkit.CheckDocumentBasics(t.Entry, data)
			}
		}
		if err != nil {
			if asJSON {
				_ = printReport(cmd, checkReport{
					Pass:     false,
					Format:   targetFormatString(t),
					Entry:    t.Entry,
					Status:   "static-error",
					Rendered: "skipped",
					Diagnostics: []render.Diagnostic{{
						Code:     "static-check-failed",
						Severity: "error",
						Message:  err.Error(),
					}},
				})
			}
			return err
		}

		report := checkReport{
			Pass:     true,
			Format:   targetFormatString(t),
			Entry:    t.Entry,
			Status:   status,
			Rendered: "skipped",
		}

		if rendered {
			spec, cleanup, prepErr := prepareRenderedTarget(cmd.Context(), t, timeout)
			if prepErr != nil {
				if asJSON {
					_ = printReport(cmd, checkReport{
						Pass:     false,
						Format:   targetFormatString(t),
						Entry:    t.Entry,
						Status:   "static-error",
						Rendered: "skipped",
						Diagnostics: []render.Diagnostic{{
							Code:     "static-check-failed",
							Severity: "error",
							Message:  prepErr.Error(),
						}},
					})
				}
				return prepErr
			}
			defer cleanup()
			res := render.Check(cmd.Context(), spec)
			report.Rendered = res.Status
			report.Browser = res.Browser
			report.ThemeInvariants = res.ThemeInvariants
			report.Diagnostics = res.Diagnostics
			report.Unverified = res.Unverified
			report.SkippedExternalURLs = res.SkippedExternalURLs
			report.Pass = res.Status == "passed"
		}

		if asJSON {
			if err := printReport(cmd, report); err != nil {
				return err
			}
			if !report.Pass {
				if report.Rendered == "unverified" {
					return fmt.Errorf("rendered check unverified: %s", firstUnverifiedReason(report.Unverified))
				}
				return fmt.Errorf("rendered check failed with %d diagnostic(s)", len(report.Diagnostics))
			}
			return nil
		}

		if !rendered {
			fmt.Fprintln(o.Out, "Checked", tui.Line(t.Entry))
			return nil
		}

		if report.Pass {
			fmt.Fprintf(o.Out, "Checked %s (rendered: passed, browser: %s)\n", tui.Line(t.Entry), tui.Line(report.Browser))
			for _, u := range report.Unverified {
				fmt.Fprintf(o.Out, "  unverified [%s]: %s\n", tui.Line(u.Scope), tui.Line(u.Reason))
			}
			return nil
		}

		if report.Rendered == "unverified" {
			reason := firstUnverifiedReason(report.Unverified)
			fmt.Fprintf(o.Out, "Unverified %s: %s\n", tui.Line(t.Entry), tui.Line(reason))
			return fmt.Errorf("rendered check unverified: %s", reason)
		}

		fmt.Fprintf(o.Out, "Failed rendered check for %s (%d diagnostic(s))\n", tui.Line(t.Entry), len(report.Diagnostics))
		for _, d := range report.Diagnostics {
			scope := d.Viewport
			if d.Mode != "" {
				scope += "/" + d.Mode
			}
			if d.Locale != "" {
				scope += " locale=" + d.Locale
			}
			if d.Slide != "" {
				scope += " slide=" + d.Slide
			}
			if d.Document != "" {
				scope += " doc=" + d.Document
			}
			if d.Selector != "" {
				fmt.Fprintf(o.Out, "  [%s] (%s) %s: %s\n", tui.Line(d.Code), tui.Line(scope), tui.Line(d.Selector), tui.Line(d.Message))
			} else {
				fmt.Fprintf(o.Out, "  [%s] (%s) %s\n", tui.Line(d.Code), tui.Line(scope), tui.Line(d.Message))
			}
		}
		return fmt.Errorf("rendered check failed with %d diagnostic(s)", len(report.Diagnostics))
	}
	return cmd
}

func firstUnverifiedReason(items []render.UnverifiedItem) string {
	if len(items) == 0 {
		return "unknown reason"
	}
	return items[0].Reason
}
