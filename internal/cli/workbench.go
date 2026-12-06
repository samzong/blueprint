package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/samzong/blueprint/internal/tui"
)

type terminalAction struct {
	in       io.Reader
	out, err io.Writer
	run      func(Options) error
	options  Options
}

func (a *terminalAction) SetStdin(in io.Reader)   { a.in = in }
func (a *terminalAction) SetStdout(out io.Writer) { a.out = out }
func (a *terminalAction) SetStderr(err io.Writer) { a.err = err }
func (a *terminalAction) Run() error {
	o := a.options
	o.In, o.Out, o.Err = a.in, a.out, a.err
	return a.run(o)
}

func runWorkbench(ctx context.Context, o Options) error {
	action := func(run func(Options) error) tea.Cmd {
		return tea.Exec(&terminalAction{options: o, run: run}, func(err error) tea.Msg { return tui.ActionMsg{Text: "Ready", Err: err} })
	}
	actions := tui.Actions{
		Check: func(path string) tea.Cmd {
			return func() tea.Msg {
				t, err := o.selectTarget(ctx, []string{path}, "")
				if err == nil {
					err = checkTarget(ctx, t)
				}
				return tui.ActionMsg{Text: "Checked " + path, Err: err}
			}
		},
		Preview: func(path string) tea.Cmd {
			return action(func(o Options) error {
				t, err := o.selectTarget(ctx, []string{path}, "")
				if err != nil {
					return err
				}
				fmt.Fprintln(o.Out, "Preview runs until Ctrl+C.")
				previewCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
				defer stop()
				err = o.preview(previewCtx, t, "", 0, true)
				if previewCtx.Err() != nil {
					return nil
				}
				return err
			})
		},
		New: func() tea.Cmd {
			return action(func(o Options) error {
				preset, err := o.choosePreset(ctx)
				if err != nil {
					return err
				}
				directory := ""
				form := huh.NewForm(huh.NewGroup(huh.NewInput().Title("Artifact directory").Value(&directory).Validate(func(s string) error {
					if s == "" {
						return fmt.Errorf("enter a directory")
					}
					return nil
				}))).WithInput(o.In).WithOutput(o.ttyOutput())
				if err := form.RunWithContext(ctx); err != nil {
					return err
				}
				return o.create(ctx, preset, o.path(directory), "", "", false)
			})
		},
	}
	_, err := tea.NewProgram(tui.New(ctx, o.CWD, actions), tea.WithContext(ctx), tea.WithInput(o.In), tea.WithOutput(o.ttyOutput())).Run()
	if ctx.Err() != nil {
		return nil
	}
	return err
}
