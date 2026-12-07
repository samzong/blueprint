package cli

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"charm.land/fang/v2"
	"github.com/charmbracelet/x/term"
	kitup "github.com/lathe-cli/kitup/go"
	kitupcobra "github.com/lathe-cli/kitup/go-cobra"
	"github.com/samzong/blueprint"
	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/version"
	"github.com/spf13/cobra"

	_ "github.com/samzong/blueprint/presets/architecture"
	_ "github.com/samzong/blueprint/presets/archive"
	_ "github.com/samzong/blueprint/presets/briefing"
	_ "github.com/samzong/blueprint/presets/dossier"
	_ "github.com/samzong/blueprint/presets/html"
	_ "github.com/samzong/blueprint/presets/pitch"
	_ "github.com/samzong/blueprint/presets/progress"
	_ "github.com/samzong/blueprint/presets/prototype"
	_ "github.com/samzong/blueprint/presets/slides"
)

type Options struct {
	CWD         string
	In          io.Reader
	Out         io.Writer
	Err         io.Writer
	StdinTTY    bool
	Interactive bool
	HTTPClient  *http.Client
	APIBaseURL  string
	OAuthConfig *delivery.CloudflareOAuthConfig
}

type plainWriter struct{ io.Writer }

func (w plainWriter) Write(p []byte) (int, error) {
	_, err := io.WriteString(w.Writer, tui.Text(string(p), true))
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

func (o Options) ttyOutput() io.Writer {
	if writer, ok := o.Out.(plainWriter); ok {
		return writer.Writer
	}
	return o.Out
}

func hasJSONFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" || strings.HasPrefix(arg, "--json=") {
			return true
		}
	}
	return false
}

func (o Options) path(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(o.CWD, path)
}

func (o Options) defaults() (Options, error) {
	if o.In == nil {
		o.In = os.Stdin
	}
	if o.Out == nil {
		o.Out = os.Stdout
	}
	if o.Err == nil {
		o.Err = os.Stderr
	}
	if o.CWD == "" {
		var err error
		o.CWD, err = os.Getwd()
		if err != nil {
			return o, err
		}
	}
	var err error
	o.CWD, err = filepath.Abs(o.CWD)
	if err == nil {
		o.CWD, err = filepath.EvalSymlinks(o.CWD)
	}
	return o, err
}

func FastPath(args []string, stdinTTY, stdoutTTY bool, getenv func(string) string) bool {
	if !stdinTTY || !stdoutTTY || hasJSONFlag(args) || getenv("NO_COLOR") != "" || getenv("TERM") == "dumb" || getenv("CI") != "" {
		return true
	}
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--version" || arg == "-v" {
			return true
		}
	}
	return false
}

func Execute(ctx context.Context, args []string, options Options) int {
	o, err := options.defaults()
	if err != nil {
		fmt.Fprintln(os.Stderr, tui.Text(err.Error(), true))
		return 1
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		fmt.Fprintln(o.Out, "blueprint "+version.Version)
		return 0
	}
	in, inOK := o.In.(*os.File)
	out, outOK := o.Out.(*os.File)
	stdinTTY, stdoutTTY := inOK && term.IsTerminal(in.Fd()), outOK && term.IsTerminal(out.Fd())
	fast := FastPath(args, stdinTTY, stdoutTTY, os.Getenv)
	o.StdinTTY = stdinTTY
	o.Interactive = stdinTTY && stdoutTTY && !hasJSONFlag(args) && os.Getenv("TERM") != "dumb" && os.Getenv("CI") == ""
	if len(args) != 0 || !o.Interactive {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	if fast {
		o.Out, o.Err = plainWriter{o.Out}, plainWriter{o.Err}
	}
	root := NewRoot(o)
	root.SetArgs(args)
	if fast {
		err = root.ExecuteContext(ctx)
	} else {
		err = fang.Execute(ctx, root, fang.WithVersion(version.Version), fang.WithErrorHandler(func(w io.Writer, _ fang.Styles, err error) { fmt.Fprintln(w, tui.Text(err.Error(), true)) }))
	}
	if err != nil {
		if fast {
			fmt.Fprintln(o.Err, "Error:", err)
		}
		return 1
	}
	return 0
}

func NewRoot(options Options) *cobra.Command {
	cobra.EnableCommandSorting = false
	o, err := options.defaults()
	root := &cobra.Command{Use: "blueprint [target]", Aliases: []string{"bp"}, Short: "Create, preview, and publish interactive web Artifacts", Version: version.Version, Args: cobra.ArbitraryArgs, SilenceErrors: true, SilenceUsage: true}
	root.CompletionOptions.HiddenDefaultCmd = true
	root.SetIn(o.In)
	root.SetOut(o.Out)
	root.SetErr(o.Err)
	root.SetVersionTemplate("blueprint {{.Version}}\n")
	root.Flags().BoolP("version", "v", false, "Show version")
	root.PersistentFlags().Bool("json", false, "Print JSON for commands that support it")
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if err != nil {
			return err
		}
		if len(args) > 1 {
			return fmt.Errorf("unknown command %q", args[0])
		}
		if len(args) == 1 {
			t, selectErr := o.selectTarget(cmd.Context(), actionPreview, args, "")
			if selectErr != nil {
				if _, statErr := os.Lstat(o.path(args[0])); os.IsNotExist(statErr) {
					return fmt.Errorf("unknown command %q", args[0])
				}
				return selectErr
			}
			return o.preview(cmd.Context(), t, "", 0, o.Interactive)
		}
		if o.Interactive {
			return runWorkbench(cmd.Context(), o)
		}
		return cmd.Help()
	}
	hiddenCreds := credentialsCommand(o)
	hiddenCreds.Hidden = true
	root.AddCommand(
		createCommand(o),
		previewCommand(o),
		deployCommand(o),
		listCommand(o),
		themeCommand(o),
		checkCommand(o),
		exportCommand(o),
		undeployCommand(o),
		hiddenCreds,
		paletteCommand(),
	)
	bundle, bundleErr := fs.Sub(blueprint.EmbeddedSkillFS, "skill/blueprint")
	if bundleErr == nil {
		skillCmd := kitupcobra.NewSkillCommand(kitupcobra.Options{AppID: "blueprint", SkillName: "blueprint", Bundle: kitup.FSBundle(bundle, "."), CWD: o.CWD, StdinTTY: o.StdinTTY, In: o.In, Out: o.Out, Err: o.Err})
		skillCmd.Hidden = true
		root.AddCommand(skillCmd)
	}
	root.InitDefaultHelpCmd()
	for _, sub := range root.Commands() {
		if sub.Name() == "help" {
			sub.Hidden = true
		}
	}
	return root
}
