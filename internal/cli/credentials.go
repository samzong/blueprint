package cli

import (
	"fmt"

	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/spf13/cobra"
)

func credentialsCommand(o Options) *cobra.Command {
	var name, account string
	cmd := &cobra.Command{Use: "credentials [target]", Short: "Show locally stored Basic Auth credentials", Args: cobra.MaximumNArgs(1)}
	projectFlag(cmd)
	cmd.Flags().StringVar(&name, "name", "", "Worker name")
	cmd.Flags().StringVar(&account, "account", "", "Cloudflare account id")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		project, _ := cmd.Flags().GetString("project")
		var selected *target
		worker := name
		if name == "" || len(args) > 0 || project != "" {
			t, err := o.selectTarget(cmd.Context(), actionCredentials, args, project)
			if err != nil {
				return err
			}
			selected = t
			if worker == "" {
				worker, err = workerName(t)
				if err != nil {
					return err
				}
			}
			if account == "" && t.Project != nil && t.Project.Manifest.Deployment != nil {
				account = t.Project.Manifest.Deployment.Account
			}
		}
		entries, err := workspace.ListCredentials(workspace.CredentialFilter{AccountID: account, WorkerName: worker})
		if err != nil {
			return err
		}
		if len(entries) == 0 && !cmd.Flags().Changed("account") && account != "" {
			entries, err = workspace.ListCredentials(workspace.CredentialFilter{WorkerName: worker})
			if err != nil {
				return err
			}
		}
		if len(entries) == 0 {
			return fmt.Errorf("no stored credentials for Worker %q; deploy with --protect first", worker)
		}
		if len(entries) > 1 {
			return fmt.Errorf("multiple accounts have credentials for Worker %q; pass --account <account-id>", worker)
		}
		entry := entries[0]
		deploymentURL := ""
		if selected != nil && selected.Project != nil {
			deployment := selected.Project.Manifest.Deployment
			if deployment != nil && deployment.WorkerName == entry.WorkerName {
				deploymentURL = deployment.URL
			}
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		if asJSON {
			return printReport(cmd, struct {
				workspace.StoredCredentialEntry
				URL string `json:"url,omitempty"`
			}{entry, deploymentURL})
		}
		if o.Interactive {
			fmt.Fprint(o.Out, tui.RenderCredentials(entry.WorkerName, entry.AccountID, entry.Username, entry.Password, deploymentURL, ""))
			return nil
		}
		fmt.Fprintf(o.Out, "Worker: %s\nAccount: %s\nUsername: %s\nPassword: %s\n", tui.Line(entry.WorkerName), tui.Line(entry.AccountID), tui.Line(entry.Username), tui.Line(entry.Password))
		if deploymentURL != "" {
			fmt.Fprintln(o.Out, "URL:", tui.Line(deploymentURL))
		}
		return nil
	}
	return cmd
}
