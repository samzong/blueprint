package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/version"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/spf13/cobra"
)

func workerSegment(raw, prefix string) string {
	var b strings.Builder
	nonASCII, letter := false, false
	for _, r := range strings.ToLower(raw) {
		if r > 127 {
			nonASCII = true
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			letter = true
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	result := strings.Trim(b.String(), "-")
	if nonASCII && letter {
		if result == "" {
			result = prefix
		}
		result += fmt.Sprintf("-%x", sha256.Sum256([]byte(raw)))[:9]
	}
	return result
}

func workerName(t *target) (string, error) {
	if t.Project != nil && t.Project.Manifest.Deployment != nil {
		return t.Project.Manifest.Deployment.WorkerName, nil
	}
	root, name := t.Path, filepath.Base(t.Path)
	if !t.Directory {
		root = filepath.Dir(t.Path)
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	if t.Project != nil {
		root = t.Project.Root
		name = t.Project.Manifest.Name
	}
	value := workerSegment(name, "artifact")
	if value == "" {
		return "", fmt.Errorf("cannot derive a Worker name; pass --name")
	}
	for dir := root; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			if !(t.Directory && dir == root && filepath.Base(dir) == name) {
				prefix := workerSegment(filepath.Base(dir), "repo")
				if prefix != "" {
					value = prefix + "-" + value
				}
			}
			break
		} else if !os.IsNotExist(err) {
			return "", err
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	if len(value) > 54 {
		suffix := fmt.Sprintf("%x", sha256.Sum256([]byte(value)))[:8]
		value = strings.TrimRight(value[:45], "-") + "-" + suffix
	}
	return value, delivery.ValidateWorkerName(value)
}

type deployConfig struct {
	Name      string
	Account   string
	Protect   bool
	Public    bool
	Rotate    bool
	NoTrack   bool
	AllowRepo bool
	Remove    bool
	DryRun    bool
	AsJSON    bool
}

type dryRunFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type dryRunReport struct {
	Worker     string       `json:"worker"`
	Kind       string       `json:"kind"`
	Entry      string       `json:"entry"`
	SingleFile bool         `json:"singleFile"`
	Files      []dryRunFile `json:"files"`
}

func deployCommand(o Options) *cobra.Command {
	var cfg deployConfig
	cmd := &cobra.Command{Use: "deploy [target]", Short: "Deploy an Artifact to Cloudflare Workers", Args: cobra.MaximumNArgs(1)}
	projectFlag(cmd)
	cmd.Flags().StringVar(&cfg.Name, "name", "", "Worker name")
	cmd.Flags().StringVar(&cfg.Account, "account", "", "Cloudflare account id or name")
	cmd.Flags().BoolVar(&cfg.Protect, "protect", false, "Require Basic Auth")
	cmd.Flags().BoolVar(&cfg.Public, "public", false, "Remove Basic Auth")
	cmd.Flags().BoolVar(&cfg.Rotate, "rotate-credentials", false, "Generate new Basic Auth credentials")
	cmd.Flags().BoolVar(&cfg.NoTrack, "no-track", false, "Do not record deployment metadata")
	cmd.Flags().BoolVar(&cfg.AllowRepo, "allow-repo", false, "Allow deploying a repository root")
	cmd.Flags().BoolVar(&cfg.Remove, "rm", false, "Remove a deployed Artifact from Cloudflare Workers")
	cmd.Flags().BoolVar(&cfg.DryRun, "dry-run", false, "Stage files and inspect what would be deployed without uploading")
	cmd.MarkFlagsMutuallyExclusive("protect", "public")
	cmd.MarkFlagsMutuallyExclusive("rotate-credentials", "public")
	cmd.MarkFlagsMutuallyExclusive("rm", "protect")
	cmd.MarkFlagsMutuallyExclusive("rm", "public")
	cmd.MarkFlagsMutuallyExclusive("rm", "rotate-credentials")
	cmd.MarkFlagsMutuallyExclusive("rm", "dry-run")
	cmd.AddCommand(deployLoginCommand(o), deployLogoutCommand(o), deployStatusCommand(o), credentialsCommand(o))
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		asJSON, _ := cmd.Flags().GetBool("json")
		cfg.AsJSON = asJSON
		if cfg.Remove {
			return o.runUndeploy(cmd, args, project, cfg.Name, cfg.Account, asJSON)
		}
		t, err := o.selectTarget(cmd.Context(), actionDeploy, args, project)
		if err != nil {
			return err
		}
		_, _, err = o.deployTarget(cmd.Context(), cmd, t, cfg)
		return err
	}
	return cmd
}

func collectStagedFiles(stageDir string) ([]dryRunFile, error) {
	files := []dryRunFile{}
	err := filepath.WalkDir(stageDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(stageDir, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		files = append(files, dryRunFile{
			Path:   filepath.ToSlash(rel),
			Size:   int64(len(data)),
			SHA256: hex.EncodeToString(sum[:]),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func (o Options) deployTarget(ctx context.Context, cmd *cobra.Command, t *target, cfg deployConfig) (*delivery.DeployResult, bool, error) {
	sourceRoot := t.Path
	if !t.Directory {
		sourceRoot = filepath.Dir(t.Path)
	}
	if t.Project == nil && t.Directory && !cfg.NoTrack && !cfg.AllowRepo {
		if _, err := os.Lstat(filepath.Join(sourceRoot, ".git")); err == nil {
			return nil, false, fmt.Errorf("refusing repository root; pass --allow-repo to deploy it")
		} else if !os.IsNotExist(err) {
			return nil, false, err
		}
	}
	if t.Project == nil && !t.Directory {
		found, err := workspace.FindProject(filepath.Dir(t.Path))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, false, err
		}
		if found != nil {
			parent, err := os.Stat(filepath.Dir(t.Path))
			if err != nil {
				return nil, false, err
			}
			root, err := os.Stat(found.Root)
			if err != nil {
				return nil, false, err
			}
			if os.SameFile(parent, root) {
				return nil, false, fmt.Errorf("refusing to deploy a non-entry file inside a managed Artifact root")
			}
		}
	}
	worker := cfg.Name
	var err error
	if worker == "" {
		worker, err = workerName(t)
		if err != nil {
			return nil, false, err
		}
	}
	if err := delivery.ValidateWorkerName(worker); err != nil {
		return nil, false, err
	}
	reportStatus := func(message string) {
		if o.Interactive && !cfg.DryRun {
			fmt.Fprintln(o.Err, tui.RenderDeployStep(message))
		}
	}
	previous := (*workspace.Deployment)(nil)
	if t.Project != nil {
		previous = t.Project.Manifest.Deployment
	}
	requestedAccount := cfg.Account
	if requestedAccount == "" && previous != nil {
		requestedAccount = previous.Account
	}
	var token string
	var resolved delivery.Account
	accountResolved := false
	if !cfg.DryRun && !cfg.NoTrack && previous != nil && previous.Credentials != nil && worker == previous.WorkerName {
		reportStatus("Checking Cloudflare account...")
		var err error
		token, resolved, err = o.resolveAccountWithToken(ctx, requestedAccount)
		if err != nil {
			return nil, false, err
		}
		accountResolved = true
		legacyAccountID := resolved.ID
		if previous.Account != "" && previous.Account != requestedAccount {
			legacy, err := o.resolveAccount(ctx, previous.Account)
			if err != nil {
				return nil, false, err
			}
			legacyAccountID = legacy.ID
		}
		existingCred, err := workspace.ReadCredentials(legacyAccountID, previous.WorkerName)
		if err != nil {
			return nil, false, err
		}
		if existingCred == nil {
			if _, err := workspace.SaveCredentials(legacyAccountID, previous.WorkerName, *previous.Credentials); err != nil {
				return nil, false, err
			}
		}
		migrated := *previous
		isProtected := true
		migrated.Protected, migrated.Account, migrated.Credentials = &isProtected, legacyAccountID, nil
		if t.Project != nil {
			if err := workspace.RecordDeployment(t.Project.Root, migrated); err != nil {
				return nil, false, err
			}
			t.Project.Manifest.Deployment = &migrated
		}
		previous = &migrated
		if existingCred == nil {
			fmt.Fprintln(o.Err, "Migrated legacy credentials to the local credential store. Rotate credentials if the manifest was committed.")
		} else {
			fmt.Fprintln(o.Err, "Cleared legacy inline credentials from .blueprint.json (kept existing local credential store entry).")
		}
	}
	reportStatus(fmt.Sprintf("Preparing %s...", worker))
	stage, err := os.MkdirTemp("", "blueprint-deploy-")
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(stage)
	site, err := stageTarget(ctx, t, stage, true)
	if err != nil {
		return nil, false, err
	}
	if cfg.DryRun {
		stagedFiles, err := collectStagedFiles(site.RootDir)
		if err != nil {
			return nil, false, err
		}
		kindName := string(catalog.KindPage)
		if t.Project != nil {
			kindName = string(t.Project.Manifest.Kind)
		} else if t.Kind == kindMarkdown {
			kindName = string(catalog.KindDocs)
		} else if t.Kind == kindSVG {
			kindName = "svg"
		}
		report := dryRunReport{
			Worker:     worker,
			Kind:       kindName,
			Entry:      t.Entry,
			SingleFile: site.SingleFile,
			Files:      stagedFiles,
		}
		if cfg.AsJSON && cmd != nil {
			return nil, false, printReport(cmd, report)
		}
		fmt.Fprintf(o.Out, "Dry run for %s (%s, %d files)\n", tui.Line(worker), kindName, len(stagedFiles))
		for _, f := range stagedFiles {
			fmt.Fprintf(o.Out, "  %s  %d B  %s\n", tui.Line(f.Path), f.Size, f.SHA256[:12])
		}
		return nil, false, nil
	}
	if !accountResolved {
		reportStatus("Checking Cloudflare account...")
		token, resolved, err = o.resolveAccountWithToken(ctx, requestedAccount)
		if err != nil {
			return nil, false, err
		}
	}
	protected := cfg.Protect || cfg.Rotate || previous != nil && (previous.Credentials != nil || previous.Protected != nil && *previous.Protected)
	if cfg.Public {
		protected = false
	}
	var credentials *delivery.Credentials
	fresh := false
	if !cfg.Public && !cfg.Rotate {
		stored, err := workspace.ReadCredentials(resolved.ID, worker)
		if err != nil {
			return nil, false, err
		}
		if stored != nil {
			credentials = &delivery.Credentials{Username: stored.Username, Password: stored.Password}
			protected = true
		} else if previous != nil && previous.Credentials != nil && previous.WorkerName == worker && (previous.Account == "" || previous.Account == resolved.ID || previous.Account == resolved.Name) {
			credentials = &delivery.Credentials{Username: previous.Credentials.Username, Password: previous.Credentials.Password}
			protected = true
		}
	}
	if protected {
		if !cfg.Rotate {
			if credentials == nil && previous != nil && previous.WorkerName == worker && previous.Protected != nil && *previous.Protected {
				return nil, false, fmt.Errorf("protected deployment has no local credentials; pass --rotate-credentials")
			}
		}
		if credentials == nil {
			generated, err := delivery.GenerateBasicAuthCredentials()
			if err != nil {
				return nil, false, err
			}
			credentials = &generated
			fresh = true
		}
	}
	if fresh {
		if _, err := workspace.SaveCredentials(resolved.ID, worker, workspace.DeployCredentials{Username: credentials.Username, Password: credentials.Password}); err != nil {
			return nil, false, err
		}
	}
	deployOpts := delivery.DeployOptions{
		Target:          site.RootDir,
		EntryPath:       site.EntryFile,
		Mode:            delivery.ModeStaticDirectory,
		WorkerName:      worker,
		Account:         resolved.ID,
		ResolvedAccount: &resolved,
		Protected:       protected,
		Credentials:     credentials,
		APIToken:        token,
		APIBaseURL:      o.APIBaseURL,
		HTTPClient:      o.HTTPClient,
	}
	if o.Interactive {
		deployOpts.OnStatus = reportStatus
	}
	result, err := delivery.Deploy(ctx, deployOpts)
	if err != nil {
		return nil, false, err
	}
	if cfg.Public {
		if err := workspace.DeleteCredentials(result.AccountID, worker); err != nil {
			return nil, false, err
		}
	}
	if !cfg.NoTrack && (t.Project != nil || t.Directory) {
		if t.Project == nil {
			if _, err := workspace.RecordProject(t.Path, catalog.KindPage, t.Entry, version.Version, workspace.RecordOptions{}); err != nil {
				return nil, false, err
			}
		}
		if err := workspace.RecordDeployment(sourceRoot, workspace.Deployment{Account: result.AccountID, Protected: &protected, Provider: "cloudflare-workers", URL: result.URL, WorkerName: worker}); err != nil {
			return nil, false, err
		}
		workspace.IndexProjectPath(sourceRoot)
	}
	if o.Interactive {
		copied := copyToClipboard(result.URL)
		user, pass := "", ""
		if credentials != nil {
			user, pass = credentials.Username, credentials.Password
		}
		fmt.Fprint(o.Out, tui.RenderDeploySuccess(result.URL, copied, fresh, protected, user, pass))
		return result, fresh, nil
	}
	fmt.Fprintln(o.Out, "Published", tui.Line(result.URL))
	if fresh {
		fmt.Fprintf(o.Out, "Basic auth enabled; username: %s, password: %s\n", tui.Line(credentials.Username), tui.Line(credentials.Password))
	} else if protected {
		fmt.Fprintln(o.Out, "Basic auth enabled (reusing stored credentials). Run blueprint credentials to view.")
	}
	return result, fresh, nil
}

func (o Options) resolveAccount(ctx context.Context, requested string) (delivery.Account, error) {
	_, account, err := o.resolveAccountWithToken(ctx, requested)
	return account, err
}

func (o Options) resolveAccountWithToken(ctx context.Context, requested string) (string, delivery.Account, error) {
	if requested == "" {
		requested = os.Getenv("CLOUDFLARE_ACCOUNT_ID")
	}
	token, err := o.resolveCloudflareToken(ctx)
	if err != nil {
		return "", delivery.Account{}, err
	}
	account, err := delivery.ResolveAccount(ctx, o.HTTPClient, o.APIBaseURL, token, requested)
	if err != nil {
		return "", delivery.Account{}, err
	}
	return token, account, nil
}
