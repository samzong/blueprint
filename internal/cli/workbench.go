package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
)

type terminalAction struct {
	in       io.Reader
	out, err io.Writer
	run      func(Options) (string, error)
	options  Options
	status   string
}

func (a *terminalAction) SetStdin(in io.Reader)   { a.in = in }
func (a *terminalAction) SetStdout(out io.Writer) { a.out = out }
func (a *terminalAction) SetStderr(err io.Writer) { a.err = err }
func (a *terminalAction) Run() error {
	o := a.options
	o.In, o.Out, o.Err = a.in, a.out, a.err
	status, err := a.run(o)
	a.status = status
	return err
}

func runWorkbench(ctx context.Context, o Options) error {
	if cached, ok, err := workspace.ListProjectsIndexed(ctx, o.CWD, workspace.ListOptions{}); err != nil || !ok || len(cached) == 0 {
		if projects, listErr := workspace.ListProjects(ctx, o.CWD, workspace.ListOptions{}); listErr == nil && len(projects) == 0 {
			return runQuickStart(ctx, o)
		}
	}
	action := func(run func(Options) (string, error)) tea.Cmd {
		ta := &terminalAction{options: o, run: run}
		return tea.Exec(ta, func(err error) tea.Msg {
			text := ta.status
			if text == "" {
				text = "Ready"
			}
			return tui.ActionMsg{Text: text, Err: err}
		})
	}
	previewPath := ""
	actions := tui.Actions{
		Check: func(path string) tea.Cmd {
			return func() tea.Msg {
				t, err := o.selectTarget(ctx, actionCheck, []string{path}, "")
				if err == nil {
					err = checkTarget(ctx, t)
				}
				return tui.ActionMsg{Text: "Checked " + tui.DisplayPath(o.CWD, path), Err: err}
			}
		},
		Preview: func(path string) tea.Cmd {
			previewPath = path
			return tea.Quit
		},
		Deploy: func(path string) tea.Cmd {
			return action(func(o Options) (string, error) {
				t, err := o.selectTarget(ctx, actionDeploy, []string{path}, "")
				if err != nil {
					return "", err
				}
				deployCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
				defer stop()
				result, fresh, err := o.deployTarget(deployCtx, t, deployConfig{})
				if err != nil {
					return "", err
				}
				if fresh {
					return "Deployed " + result.URL + " (run blueprint credentials for auth)", nil
				}
				return "Deployed " + result.URL, nil
			})
		},
		New: func() tea.Cmd {
			return action(func(o Options) (string, error) {
				preset, err := o.choosePreset(ctx)
				if err != nil {
					return "", err
				}
				directory := ""
				form := huh.NewForm(huh.NewGroup(huh.NewInput().Title("Artifact directory").Value(&directory).Validate(func(s string) error {
					if s == "" {
						return fmt.Errorf("enter a directory")
					}
					return nil
				}))).WithInput(o.In).WithOutput(o.ttyOutput())
				if err := form.RunWithContext(ctx); err != nil {
					return "", err
				}
				if err := o.create(ctx, preset, o.path(directory), "", "", false); err != nil {
					return "", err
				}
				return "Created " + directory, nil
			})
		},
	}
	_, err := tea.NewProgram(tui.New(ctx, o.CWD, actions), tea.WithContext(ctx), tea.WithInput(o.In), tea.WithOutput(o.ttyOutput())).Run()
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	if previewPath != "" {
		return runForegroundPreview(ctx, o, previewPath)
	}
	return nil
}

func runForegroundPreview(ctx context.Context, o Options, path string) error {
	t, err := o.selectTarget(ctx, actionPreview, []string{path}, "")
	if err != nil {
		return err
	}
	previewCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = o.preview(previewCtx, t, "", 0, true)
	if previewCtx.Err() != nil {
		return nil
	}
	return err
}

func runQuickStart(ctx context.Context, o Options) error {
	preset := "html"
	directory := "my-artifact"
	form := huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().
			Title("No Artifacts here — start a new one").
			Options(
				huh.NewOption("html - Standalone HTML page", "html"),
				huh.NewOption("deck - Slides and presentation deck", "deck"),
				huh.NewOption("archive - Searchable Markdown site", "archive"),
				huh.NewOption("architecture - System architecture diagram", "architecture"),
			).
			Value(&preset),
		huh.NewInput().
			Title("Directory").
			Value(&directory).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("enter a directory")
				}
				return nil
			}),
	)).WithInput(o.In).WithOutput(o.ttyOutput())
	if err := form.RunWithContext(ctx); err != nil {
		if errors.Is(err, huh.ErrUserAborted) || ctx.Err() != nil {
			return nil
		}
		return err
	}
	targetDir := o.path(strings.TrimSpace(directory))
	if err := o.create(ctx, preset, targetDir, "", "", false); err != nil {
		return err
	}
	return runForegroundPreview(ctx, o, targetDir)
}
