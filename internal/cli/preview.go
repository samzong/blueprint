package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/samzong/blueprint/internal/bundler"
	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/samzong/blueprint/presets/archive"
	"github.com/spf13/cobra"
)

func stageTarget(ctx context.Context, t *target, dst string) (catalog.SiteOutput, error) {
	if t.Project != nil {
		if err := workspace.AssertSafeSiteDirectory(t.Project.Root); err != nil {
			return catalog.SiteOutput{}, err
		}
		manifest, err := workspace.ReadCompatibleManifest(t.Project.Root, t.Project.Manifest.Preset)
		if err != nil {
			return catalog.SiteOutput{}, err
		}
		if manifest == nil {
			return catalog.SiteOutput{}, fmt.Errorf("Artifact manifest disappeared")
		}
		if err := themes.VerifySnapshot(t.Project.Root, manifest.Theme); err != nil {
			return catalog.SiteOutput{}, err
		}
		return t.Preset.StageSite(catalog.BuildContext{Context: ctx, ProjectRoot: t.Project.Root}, dst)
	}
	if t.Kind == kindTSX {
		projectRoot := t.Path
		if !t.Directory {
			projectRoot = filepath.Dir(t.Path)
		}
		if err := workspace.AssertSafeSiteDirectory(projectRoot); err != nil {
			return catalog.SiteOutput{}, err
		}
		relEntry, err := filepath.Rel(projectRoot, t.Entry)
		if err != nil {
			return catalog.SiteOutput{}, err
		}
		title := strings.TrimSuffix(filepath.Base(t.Path), filepath.Ext(t.Path))
		result, err := bundler.BundleAppDir(ctx, bundler.AppBundleOptions{
			ProjectRoot: projectRoot,
			EntryPath:   filepath.ToSlash(relEntry),
			OutDir:      dst,
			Title:       title,
			Minify:      true,
		})
		if err != nil {
			return catalog.SiteOutput{}, err
		}
		return catalog.SiteOutput{RootDir: dst, EntryFile: result.EntryHTML}, nil
	}
	if t.Kind == kindMarkdown {
		dir := t.Path
		if !t.Directory {
			dir = filepath.Dir(t.Path)
		}
		if err := workspace.AssertSafeSiteDirectory(dir); err != nil {
			return catalog.SiteOutput{}, err
		}
		return archive.StageMarkdown(ctx, t.Path, dst)
	}
	if err := checkTarget(ctx, t); err != nil {
		return catalog.SiteOutput{}, err
	}
	var err error
	if t.Directory {
		_, err = delivery.StageDirectory(t.Path, dst)
	} else {
		raw, readErr := readTargetHTML(t.Entry)
		if readErr != nil {
			return catalog.SiteOutput{}, readErr
		}
		if _, checkErr := htmlkit.CheckExternalHTML(t.Entry, raw, false); checkErr != nil {
			return catalog.SiteOutput{}, checkErr
		}
		_, err = delivery.StageSingleFile(t.Entry, dst, false)
	}
	return catalog.SiteOutput{RootDir: dst, EntryFile: filepath.Join(dst, "index.html")}, err
}

func previewCommand(o Options) *cobra.Command {
	var root string
	var port int
	var open, noOpen bool
	cmd := &cobra.Command{Use: "preview [target]", Short: "Preview an Artifact with live reload", Args: cobra.MaximumNArgs(1)}
	projectFlag(cmd)
	cmd.Flags().StringVar(&root, "root", "", "Additional safe static directory")
	cmd.Flags().IntVar(&port, "port", 0, "Local port (0 selects an available port)")
	cmd.Flags().BoolVar(&open, "open", false, "Open the browser")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "Do not open the browser automatically")
	cmd.MarkFlagsMutuallyExclusive("open", "no-open")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		t, err := o.selectTarget(cmd.Context(), actionPreview, args, project)
		if err != nil {
			return err
		}
		shouldOpen := open
		if !cmd.Flags().Changed("open") && !cmd.Flags().Changed("no-open") {
			shouldOpen = o.Interactive
		}
		return o.preview(cmd.Context(), t, root, port, shouldOpen)
	}
	return cmd
}

func (o Options) preview(ctx context.Context, t *target, additional string, port int, open bool) error {
	if additional != "" {
		additional = o.path(additional)
		if err := workspace.AssertSafeSiteDirectory(additional); err != nil {
			return err
		}
	}
	if additional != "" {
		var err error
		additional, err = filepath.EvalSymlinks(additional)
		if err != nil {
			return err
		}
	}
	directCompiled := t.Project == nil && (t.Kind == kindTSX || t.Kind == kindMarkdown)
	if t.Project == nil && t.Directory && !directCompiled {
		if _, err := os.Stat(filepath.Join(t.Path, "index.html")); os.IsNotExist(err) {
			candidates, err := filepath.Glob(filepath.Join(t.Path, "*.html"))
			if err != nil {
				return err
			}
			return fmt.Errorf("directory preview requires index.html; HTML files: %s", strings.Join(candidates, ", "))
		} else if err != nil {
			return err
		}
	}
	standalone := t.Project == nil && !t.Directory && !directCompiled
	rooted := false
	if standalone {
		raw, err := readTargetHTML(t.Entry)
		if err != nil {
			return err
		}
		localAssets, err := htmlkit.CheckExternalHTML(t.Entry, raw, true)
		if err != nil {
			return err
		}
		if len(localAssets) > 0 && additional == "" {
			fmt.Fprintln(o.Err, "Warning: relative assets require --root; preview stages only the HTML file:", tui.Line(strings.Join(localAssets, ", ")))
		}
		if additional != "" {
			rel, err := filepath.Rel(additional, t.Entry)
			rooted = err == nil && filepath.IsLocal(rel)
		}
	}
	var errorMu sync.Mutex
	opts := delivery.PreviewOptions{Port: port, OpenBrowser: false, AdditionalRoot: additional, OnError: func(err error) {
		errorMu.Lock()
		defer errorMu.Unlock()
		fmt.Fprintln(o.Err, "Preview:", tui.Text(err.Error(), true))
	}}
	var parent string
	var server *delivery.PreviewServer
	var mu sync.Mutex
	ready := make(chan struct{})
	if standalone && !rooted || directCompiled || t.Project != nil && t.Project.Manifest.Preset != catalog.PresetHTML {
		var err error
		parent, err = os.MkdirTemp("", "blueprint-preview-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(parent)
		current := ""
		build := func(ctx context.Context) (catalog.SiteOutput, error) {
			dir, err := os.MkdirTemp(parent, "site-")
			if err != nil {
				return catalog.SiteOutput{}, err
			}
			var site catalog.SiteOutput
			if standalone {
				raw, readErr := readTargetHTML(t.Entry)
				if readErr != nil {
					err = readErr
				} else {
					_, err = htmlkit.CheckExternalHTML(t.Entry, raw, true)
				}
				if err == nil {
					_, err = delivery.StageSingleFile(t.Entry, dir, false)
				}
				site = catalog.SiteOutput{RootDir: dir, EntryFile: filepath.Join(dir, "index.html")}
			} else {
				site, err = stageTarget(ctx, t, dir)
			}
			if err != nil {
				os.RemoveAll(dir)
				return site, err
			}
			return site, nil
		}
		site, err := build(ctx)
		if err != nil {
			return err
		}
		current = site.RootDir
		opts.RootDir, opts.EntryPath = site.RootDir, site.EntryFile
		if standalone {
			opts.WatchPaths = []string{t.Entry}
		} else if directCompiled {
			opts.WatchPaths = []string{t.Path}
		} else {
			for _, name := range []string{"src", "index.html"} {
				path := filepath.Join(t.Project.Root, name)
				if _, err := os.Lstat(path); err == nil {
					opts.WatchPaths = append(opts.WatchPaths, path)
				}
			}
			if len(opts.WatchPaths) == 0 {
				opts.WatchPaths = []string{t.Project.Root}
			}
		}
		opts.Rebuild = func(ctx context.Context) (string, error) {
			select {
			case <-ready:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			if server == nil {
				return "", fmt.Errorf("preview did not start")
			}
			mu.Lock()
			defer mu.Unlock()
			next, err := build(ctx)
			if err != nil {
				return "", err
			}
			if err := server.SwapRoot(next.RootDir); err != nil {
				os.RemoveAll(next.RootDir)
				return "", err
			}
			previous := current
			current = next.RootDir
			os.RemoveAll(previous)
			return "", nil
		}
	} else {
		if err := checkTarget(ctx, t); err != nil {
			return err
		}
		opts.RootDir = filepath.Dir(t.Entry)
		opts.EntryPath = t.Entry
		if t.Directory {
			opts.RootDir = t.Path
		}
		if rooted {
			opts.RootDir = additional
			opts.AdditionalRoot = ""
		}
	}
	var err error
	server, err = delivery.StartPreview(ctx, opts)
	close(ready)
	if err != nil {
		return err
	}
	defer server.Close()
	if opts.Rebuild != nil && t.Project != nil {
		stop, err := watchTheme(ctx, t.Project.Root, opts.Rebuild, server.TriggerReload, opts.OnError)
		if err != nil {
			return err
		}
		defer stop()
	}
	fmt.Fprintln(o.Out, "Open", server.URL())
	if open {
		if err := openPreviewBrowser(server.URL()); err != nil {
			opts.OnError(err)
		}
	}
	return server.Wait()
}

func openPreviewBrowser(u string) error {
	if !strings.HasPrefix(u, "http://127.0.0.1:") {
		return fmt.Errorf("browser URL must use the local preview server")
	}
	safeURL := strings.ReplaceAll(u, "&", "%26")
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", safeURL)
	case "linux":
		command = exec.Command("xdg-open", safeURL)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", safeURL)
	default:
		return fmt.Errorf("browser opening is unavailable on %s", runtime.GOOS)
	}
	return command.Run()
}
