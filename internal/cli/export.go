package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/diagram"
	"github.com/samzong/blueprint/internal/htmlsite"
	"github.com/samzong/blueprint/internal/llmskit"
	"github.com/samzong/blueprint/internal/markdown"
	"github.com/samzong/blueprint/internal/render"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/spf13/cobra"
)

func exportCommand(o Options) *cobra.Command {
	var format, output, lang string
	var timeout time.Duration
	cmd := &cobra.Command{Use: "export [target]", Short: "Export a Blueprint Artifact or SVG diagram as SVG, PNG, PDF, or llms.txt", Args: cobra.MaximumNArgs(1)}
	projectFlag(cmd)
	cmd.Flags().StringVar(&format, "format", "svg", "Export format: svg, png, pdf, or llms")
	cmd.Flags().StringVar(&output, "output", "", "Export path")
	cmd.Flags().StringVar(&lang, "lang", "", "Locale code for PDF export, such as en or zh-CN")
	cmd.Flags().DurationVar(&timeout, "timeout", 45*time.Second, "Render timeout for PDF export")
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
		if strings.TrimSpace(lang) != "" && normalizedFormat != "pdf" {
			return fmt.Errorf("--lang is only supported with --format pdf")
		}
		switch normalizedFormat {
		case "llms":
			exported, err := o.exportLLMs(cmd.Context(), t, output)
			if err != nil {
				return err
			}
			fmt.Fprintln(o.Out, "Exported", tui.Line(exported))
			return nil
		case "pdf":
			exported, err := o.exportPDF(cmd.Context(), t, output, lang, timeout)
			if err != nil {
				return err
			}
			fmt.Fprintln(o.Out, "Exported", tui.Line(exported))
			return nil
		case "svg", "png":
		default:
			return fmt.Errorf("unsupported export format %q: expected svg, png, pdf, or llms", format)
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
		if _, err := markdown.StageMarkdown(ctx, t.Path, tmp); err != nil {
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

func (o Options) exportPDF(ctx context.Context, t *target, output, lang string, timeout time.Duration) (string, error) {
	var (
		baseRoot       string
		defaultOut     string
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
		protectedPaths = append(protectedPaths, entryAbs, filepath.Join(t.Project.Root, workspace.ManifestFilename))
		if strings.EqualFold(filepath.Ext(entryAbs), ".svg") {
			if _, err := diagram.CheckFile(ctx, entryAbs); err != nil {
				return "", err
			}
		} else {
			raw, err := readTargetHTML(entryAbs)
			if err != nil {
				return "", err
			}
			if err := htmlsite.CheckContent(entryAbs, raw, true); err != nil {
				return "", err
			}
		}
		baseRoot = siteRoot
		stem := t.Project.Manifest.Name
		if strings.TrimSpace(stem) == "" {
			stem = filepath.Base(t.Project.Root)
		}
		defaultOut = filepath.Join(siteRoot, defaultPDFName(stem, lang))
	case t.Kind == kindSVG:
		if _, err := diagram.CheckFile(ctx, t.Entry); err != nil {
			return "", err
		}
		protectedPaths = append(protectedPaths, t.Entry)
		if t.Directory {
			baseRoot = t.Path
			defaultOut = filepath.Join(t.Path, defaultPDFName(filepath.Base(t.Path), lang))
		} else {
			baseRoot = filepath.Dir(t.Entry)
			stem := strings.TrimSuffix(filepath.Base(t.Entry), filepath.Ext(t.Entry))
			defaultOut = filepath.Join(baseRoot, defaultPDFName(stem, lang))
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
		if t.Directory {
			baseRoot = t.Path
			defaultOut = filepath.Join(t.Path, defaultPDFName(filepath.Base(t.Path), lang))
		} else {
			baseRoot = filepath.Dir(t.Entry)
			stem := strings.TrimSuffix(filepath.Base(t.Entry), filepath.Ext(t.Entry))
			defaultOut = filepath.Join(baseRoot, defaultPDFName(stem, lang))
		}
	default:
		protectedPaths = append(protectedPaths, t.Entry)
		if t.Directory {
			baseRoot = t.Path
			defaultOut = filepath.Join(t.Path, defaultPDFName(filepath.Base(t.Path), lang))
		} else {
			baseRoot = filepath.Dir(t.Entry)
			stem := strings.TrimSuffix(filepath.Base(t.Entry), filepath.Ext(t.Entry))
			defaultOut = filepath.Join(baseRoot, defaultPDFName(stem, lang))
		}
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

	spec, cleanup, err := prepareRenderedTarget(ctx, t, timeout)
	if err != nil {
		return "", err
	}
	defer cleanup()

	pdfBytes, err := render.ExportPDF(ctx, render.PDFOptions{
		Format:         spec.Format,
		RootDir:        spec.RootDir,
		AdditionalRoot: spec.AdditionalRoot,
		EntryFile:      spec.EntryFile,
		Lang:           lang,
		Timeout:        timeout,
	})
	if err != nil {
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
	if err := workspace.AtomicWrite(outRoot, filepath.Base(outPath), pdfBytes, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

func defaultPDFName(stem, lang string) string {
	base := sanitizePDFToken(stem)
	if base == "" {
		base = "artifact"
	}
	if trimmedLang := sanitizePDFToken(lang); trimmedLang != "" {
		base += "-" + trimmedLang
	}
	return base + ".pdf"
}

func sanitizePDFToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	lastDash := false
	for _, r := range trimmed {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
			lastDash = false
		} else if r == '-' || r == '.' || unicode.IsSpace(r) {
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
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
