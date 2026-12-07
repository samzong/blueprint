package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/spf13/cobra"
)

type undeployResult struct {
	AccountID  string `json:"accountId"`
	WorkerName string `json:"workerName"`
	Cleared    bool   `json:"cleared"`
}

type deployAuthStatus struct {
	Authenticated bool   `json:"authenticated"`
	Source        string `json:"source"`
	ExpiresAt     string `json:"expiresAt,omitempty"`
}

func (o Options) oauthConfig() delivery.CloudflareOAuthConfig {
	cfg := delivery.CloudflareOAuthConfig{
		HTTPClient:  o.HTTPClient,
		OpenBrowser: openExternalURL,
	}
	if o.OAuthConfig != nil {
		cfg = *o.OAuthConfig
		if cfg.HTTPClient == nil {
			cfg.HTTPClient = o.HTTPClient
		}
	}
	return cfg
}

func (o Options) resolveCloudflareToken(ctx context.Context) (string, error) {
	if token := strings.TrimSpace(os.Getenv("CLOUDFLARE_API_TOKEN")); token != "" {
		return token, nil
	}
	stored, err := workspace.ReadCloudflareOAuthToken()
	if err != nil {
		return "", err
	}
	if stored != nil {
		if !stored.Expired(time.Now().UTC()) {
			return stored.AccessToken, nil
		}
		if stored.RefreshToken != "" {
			refreshed, refreshErr := delivery.RefreshCloudflareOAuthToken(ctx, o.oauthConfig(), stored.RefreshToken)
			if refreshErr == nil {
				next := workspace.CloudflareOAuthToken{
					AccessToken:  refreshed.AccessToken,
					RefreshToken: refreshed.RefreshToken,
					TokenType:    refreshed.TokenType,
					Scope:        refreshed.Scope,
					ExpiresAt:    refreshed.ExpiresAt,
				}
				if next.RefreshToken == "" {
					next.RefreshToken = stored.RefreshToken
				}
				if saveErr := workspace.SaveCloudflareOAuthToken(next); saveErr != nil {
					return "", saveErr
				}
				return next.AccessToken, nil
			}
			if !o.Interactive {
				return "", fmt.Errorf("Cloudflare OAuth token expired and refresh failed: %w", refreshErr)
			}
		} else if !o.Interactive {
			return "", errors.New("Cloudflare OAuth token expired; run blueprint deploy login")
		}
	}
	if !o.Interactive {
		return "", errors.New(delivery.MissingAPITokenGuidance)
	}
	token, err := o.runCloudflareLogin(ctx)
	if err != nil {
		return "", err
	}
	return token.AccessToken, nil
}

func (o Options) runCloudflareLogin(ctx context.Context) (workspace.CloudflareOAuthToken, error) {
	resp, err := delivery.CloudflareOAuthLogin(ctx, o.oauthConfig(), func(authURL string) {
		fmt.Fprintln(o.Err, "Open this URL to sign in to Cloudflare:", tui.Line(authURL))
	})
	if err != nil {
		return workspace.CloudflareOAuthToken{}, err
	}
	stored := workspace.CloudflareOAuthToken{
		AccessToken:  resp.AccessToken,
		RefreshToken: resp.RefreshToken,
		TokenType:    resp.TokenType,
		Scope:        resp.Scope,
		ExpiresAt:    resp.ExpiresAt,
	}
	if err := workspace.SaveCloudflareOAuthToken(stored); err != nil {
		return workspace.CloudflareOAuthToken{}, err
	}
	return stored, nil
}

func deployLoginCommand(o Options) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Sign in to Cloudflare via browser OAuth",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !o.Interactive && o.OAuthConfig == nil {
				return errors.New("interactive terminal required for Cloudflare OAuth login; set CLOUDFLARE_API_TOKEN for non-interactive use")
			}
			stored, err := o.runCloudflareLogin(cmd.Context())
			if err != nil {
				return err
			}
			asJSON, _ := cmd.Flags().GetBool("json")
			if asJSON {
				status := deployAuthStatus{Authenticated: true, Source: "oauth"}
				if !stored.ExpiresAt.IsZero() {
					status.ExpiresAt = stored.ExpiresAt.UTC().Format(time.RFC3339)
				}
				return printReport(cmd, status)
			}
			fmt.Fprintln(o.Out, "Signed in to Cloudflare.")
			return nil
		},
	}
}

func deployLogoutCommand(o Options) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Sign out of Cloudflare and remove stored OAuth token",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			stored, err := workspace.ReadCloudflareOAuthToken()
			if err != nil {
				return err
			}
			if stored != nil {
				tokenToRevoke := stored.RefreshToken
				if tokenToRevoke == "" {
					tokenToRevoke = stored.AccessToken
				}
				_ = delivery.RevokeCloudflareOAuthToken(cmd.Context(), o.oauthConfig(), tokenToRevoke)
			}
			if err := workspace.DeleteCloudflareOAuthToken(); err != nil {
				return err
			}
			asJSON, _ := cmd.Flags().GetBool("json")
			if asJSON {
				return printReport(cmd, deployAuthStatus{Authenticated: false, Source: "none"})
			}
			fmt.Fprintln(o.Out, "Signed out of Cloudflare.")
			return nil
		},
	}
}

func deployStatusCommand(o Options) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show Cloudflare authentication status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			status := deployAuthStatus{Authenticated: false, Source: "none"}
			if strings.TrimSpace(os.Getenv("CLOUDFLARE_API_TOKEN")) != "" {
				status = deployAuthStatus{Authenticated: true, Source: "env"}
			} else {
				stored, err := workspace.ReadCloudflareOAuthToken()
				if err != nil {
					return err
				}
				if stored != nil && (!stored.Expired(time.Now().UTC()) || stored.RefreshToken != "") {
					status = deployAuthStatus{Authenticated: true, Source: "oauth"}
					if !stored.ExpiresAt.IsZero() {
						status.ExpiresAt = stored.ExpiresAt.UTC().Format(time.RFC3339)
					}
				}
			}
			asJSON, _ := cmd.Flags().GetBool("json")
			if asJSON {
				return printReport(cmd, status)
			}
			if !status.Authenticated {
				fmt.Fprintln(o.Out, "Not signed in to Cloudflare. Run blueprint deploy login or set CLOUDFLARE_API_TOKEN.")
				return nil
			}
			if status.ExpiresAt != "" {
				fmt.Fprintf(o.Out, "Authenticated via %s (expires %s)\n", status.Source, status.ExpiresAt)
			} else {
				fmt.Fprintf(o.Out, "Authenticated via %s\n", status.Source)
			}
			return nil
		},
	}
}

func undeployCommand(o Options) *cobra.Command {
	var name, account string
	cmd := &cobra.Command{
		Use:    "undeploy [target]",
		Short:  "Remove a deployed Artifact from Cloudflare Workers",
		Args:   cobra.MaximumNArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			project, _ := cmd.Flags().GetString("project")
			asJSON, _ := cmd.Flags().GetBool("json")
			return o.runUndeploy(cmd, args, project, name, account, asJSON)
		},
	}
	projectFlag(cmd)
	cmd.Flags().StringVar(&name, "name", "", "Worker name")
	cmd.Flags().StringVar(&account, "account", "", "Cloudflare account id or name")
	return cmd
}

func (o Options) runUndeploy(cmd *cobra.Command, args []string, project, name, account string, asJSON bool) error {
	var selected *target
	worker := strings.TrimSpace(name)
	requestedAccount := strings.TrimSpace(account)

	if worker == "" || len(args) > 0 || project != "" {
		t, err := o.selectTarget(cmd.Context(), actionUndeploy, args, project)
		if err != nil {
			return err
		}
		selected = t
		if t.Project != nil && t.Project.Manifest.Deployment != nil {
			if worker == "" {
				worker = t.Project.Manifest.Deployment.WorkerName
			}
			if requestedAccount == "" {
				requestedAccount = t.Project.Manifest.Deployment.Account
			}
		} else if worker == "" {
			return fmt.Errorf("Artifact has no recorded deployment; pass --name <worker> to delete a remote Worker")
		}
	}
	if err := delivery.ValidateWorkerName(worker); err != nil {
		return err
	}
	token, resolved, err := o.resolveAccountWithToken(cmd.Context(), requestedAccount)
	if err != nil {
		return err
	}
	if err := delivery.DeleteWorker(cmd.Context(), delivery.DeleteWorkerOptions{
		WorkerName: worker,
		AccountID:  resolved.ID,
		APIToken:   token,
		APIBaseURL: o.APIBaseURL,
		HTTPClient: o.HTTPClient,
	}); err != nil {
		return err
	}
	if err := workspace.DeleteCredentials(resolved.ID, worker); err != nil {
		return err
	}
	cleared := false
	if selected != nil && selected.Project != nil {
		dep := selected.Project.Manifest.Deployment
		if dep != nil && dep.WorkerName == worker && (dep.Account == "" || dep.Account == resolved.ID) {
			if err := workspace.ClearDeployment(selected.Project.Root); err != nil {
				return err
			}
			cleared = true
		}
	}
	res := undeployResult{AccountID: resolved.ID, WorkerName: worker, Cleared: cleared}
	if asJSON {
		return printReport(cmd, res)
	}
	if o.Interactive {
		fmt.Fprint(o.Out, tui.RenderRemoved(worker))
		return nil
	}
	fmt.Fprintln(o.Out, "Removed", tui.Line(worker))
	return nil
}

func openExternalURL(u string) error {
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://127.0.0.1:") && !strings.HasPrefix(u, "http://localhost:") {
		return fmt.Errorf("refusing to open non-HTTP URL")
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", u)
	case "linux":
		command = exec.Command("xdg-open", u)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		return fmt.Errorf("browser opening is unavailable on %s", runtime.GOOS)
	}
	return command.Run()
}

func copyToClipboard(text string) bool {
	if text == "" {
		return false
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("pbcopy")
	case "linux":
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd = exec.Command("wl-copy")
		} else if _, err := exec.LookPath("xclip"); err == nil {
			cmd = exec.Command("xclip", "-selection", "clipboard")
		} else {
			return false
		}
	case "windows":
		cmd = exec.Command("clip")
	default:
		return false
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run() == nil
}
