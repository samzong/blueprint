package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

func deployCommand(o Options) *cobra.Command {
	var name, account string
	var protect, public, rotate, noTrack, allowRepo bool
	cmd := &cobra.Command{Use: "deploy [target]", Short: "Deploy an Artifact to Cloudflare Workers", Args: cobra.MaximumNArgs(1)}
	projectFlag(cmd)
	cmd.Flags().StringVar(&name, "name", "", "Worker name")
	cmd.Flags().StringVar(&account, "account", "", "Cloudflare account id or name")
	cmd.Flags().BoolVar(&protect, "protect", false, "Require Basic Auth")
	cmd.Flags().BoolVar(&public, "public", false, "Remove Basic Auth")
	cmd.Flags().BoolVar(&rotate, "rotate-credentials", false, "Generate new Basic Auth credentials")
	cmd.Flags().BoolVar(&noTrack, "no-track", false, "Do not record deployment metadata")
	cmd.Flags().BoolVar(&allowRepo, "allow-repo", false, "Allow deploying a repository root")
	cmd.MarkFlagsMutuallyExclusive("protect", "public")
	cmd.MarkFlagsMutuallyExclusive("rotate-credentials", "public")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		t, err := o.selectTarget(cmd.Context(), args, project)
		if err != nil {
			return err
		}
		sourceRoot := t.Path
		if !t.Directory {
			sourceRoot = filepath.Dir(t.Path)
		}
		if t.Project == nil && t.Directory && !noTrack && !allowRepo {
			if _, err := os.Lstat(filepath.Join(sourceRoot, ".git")); err == nil {
				return fmt.Errorf("refusing repository root; pass --allow-repo to deploy it")
			} else if !os.IsNotExist(err) {
				return err
			}
		}
		if t.Project == nil && !t.Directory {
			found, err := workspace.FindProject(filepath.Dir(t.Path))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if found != nil {
				parent, err := os.Stat(filepath.Dir(t.Path))
				if err != nil {
					return err
				}
				root, err := os.Stat(found.Root)
				if err != nil {
					return err
				}
				if os.SameFile(parent, root) {
					return fmt.Errorf("refusing to deploy a non-entry file inside a managed Artifact root")
				}
			}
		}
		worker := name
		if worker == "" {
			worker, err = workerName(t)
			if err != nil {
				return err
			}
		}
		if err := delivery.ValidateWorkerName(worker); err != nil {
			return err
		}
		reportStatus := func(message string) {
			if o.Interactive {
				fmt.Fprintln(o.Err, tui.Line(message))
			}
		}
		reportStatus(fmt.Sprintf("Preparing %s...", worker))
		stage, err := os.MkdirTemp("", "blueprint-deploy-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		site, err := stageTarget(cmd.Context(), t, stage)
		if err != nil {
			return err
		}
		previous := (*workspace.Deployment)(nil)
		if t.Project != nil {
			previous = t.Project.Manifest.Deployment
		}
		requestedAccount := account
		if requestedAccount == "" && previous != nil {
			requestedAccount = previous.Account
		}
		reportStatus("Checking Cloudflare account...")
		resolved, wrangler, err := o.resolveAccount(cmd.Context(), requestedAccount)
		if err != nil {
			return err
		}
		if previous != nil && previous.Credentials != nil {
			legacyAccountID := resolved.ID
			if previous.Account != "" && previous.Account != requestedAccount {
				legacy, _, err := o.resolveAccount(cmd.Context(), previous.Account)
				if err != nil {
					return err
				}
				legacyAccountID = legacy.ID
			}
			if _, err := workspace.SaveCredentials(legacyAccountID, previous.WorkerName, *previous.Credentials); err != nil {
				return err
			}
			migrated := *previous
			isProtected := true
			migrated.Protected, migrated.Account, migrated.Credentials = &isProtected, legacyAccountID, nil
			if err := workspace.RecordDeployment(t.Project.Root, migrated); err != nil {
				return err
			}
			previous = &migrated
			fmt.Fprintln(o.Err, "Migrated legacy credentials to the local credential store. Rotate credentials if the manifest was committed.")
		}
		protected := protect || rotate || previous != nil && (previous.Credentials != nil || previous.Protected != nil && *previous.Protected)
		if public {
			protected = false
		}
		var credentials *delivery.Credentials
		fresh := false
		if !public && !rotate {
			stored, err := workspace.ReadCredentials(resolved.ID, worker)
			if err != nil {
				return err
			}
			if stored != nil {
				credentials = &delivery.Credentials{Username: stored.Username, Password: stored.Password}
				protected = true
			}
		}
		if protected {
			if !rotate {
				if credentials == nil && previous != nil && previous.WorkerName == worker && previous.Protected != nil && *previous.Protected {
					return fmt.Errorf("protected deployment has no local credentials; pass --rotate-credentials")
				}
			}
			if credentials == nil {
				generated, err := delivery.GenerateBasicAuthCredentials()
				if err != nil {
					return err
				}
				credentials = &generated
				fresh = true
			}
		}
		if fresh {
			if _, err := workspace.SaveCredentials(resolved.ID, worker, workspace.DeployCredentials{Username: credentials.Username, Password: credentials.Password}); err != nil {
				return err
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
			APIBaseURL:      o.APIBaseURL,
			HTTPClient:      o.HTTPClient,
			Wrangler:        wrangler,
		}
		if o.Interactive {
			deployOpts.StreamOut = o.Err
			deployOpts.StreamErr = o.Err
			deployOpts.OnStatus = reportStatus
		}
		result, err := delivery.Deploy(cmd.Context(), deployOpts)
		if err != nil {
			return err
		}
		if public {
			if err := workspace.DeleteCredentials(result.AccountID, worker); err != nil {
				return err
			}
		}
		if !noTrack && (t.Project != nil || t.Directory) {
			if t.Project == nil {
				if _, err := workspace.RecordProject(t.Path, catalog.PresetHTML, t.Entry, version.Version, workspace.RecordOptions{}); err != nil {
					return err
				}
			}
			if err := workspace.RecordDeployment(sourceRoot, workspace.Deployment{Account: result.AccountID, Protected: &protected, Provider: "cloudflare-workers", URL: result.URL, WorkerName: worker}); err != nil {
				return err
			}
		}
		fmt.Fprintln(o.Out, "Published", tui.Line(result.URL))
		if fresh {
			fmt.Fprintf(o.Out, "Basic auth enabled; username: %s, password: %s\n", tui.Line(credentials.Username), tui.Line(credentials.Password))
		} else if protected {
			fmt.Fprintln(o.Out, "Basic auth enabled (reusing stored credentials). Run blueprint credentials to view.")
		}
		return nil
	}
	return cmd
}

func (o Options) resolveAccount(ctx context.Context, requested string) (delivery.Account, *delivery.WranglerCommand, error) {
	if requested == "" {
		requested = os.Getenv("CLOUDFLARE_ACCOUNT_ID")
	}
	if token := os.Getenv("CLOUDFLARE_API_TOKEN"); token != "" {
		account, err := delivery.ResolveAccount(ctx, o.HTTPClient, o.APIBaseURL, token, requested)
		return account, nil, err
	}
	wrangler, err := delivery.ResolveWrangler(ctx)
	if err != nil {
		return delivery.Account{}, nil, err
	}
	account, err := delivery.ResolveWranglerAccount(ctx, wrangler, requested)
	return account, &wrangler, err
}
