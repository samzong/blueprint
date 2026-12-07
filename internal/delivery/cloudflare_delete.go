package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

type DeleteWorkerOptions struct {
	WorkerName string
	AccountID  string
	APIToken   string
	APIBaseURL string
	HTTPClient *http.Client
}

func DeleteWorker(ctx context.Context, opts DeleteWorkerOptions) error {
	if err := ValidateWorkerName(opts.WorkerName); err != nil {
		return err
	}
	if strings.TrimSpace(opts.AccountID) == "" {
		return errors.New("Cloudflare account ID is required")
	}
	token := strings.TrimSpace(opts.APIToken)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("CLOUDFLARE_API_TOKEN"))
	}
	if token == "" {
		return errors.New(MissingAPITokenGuidance)
	}
	client := resolveHTTPClient(opts.HTTPClient)
	endpoint := fmt.Sprintf("%s/accounts/%s/workers/scripts/%s", resolveAPIBase(opts.APIBaseURL), opts.AccountID, opts.WorkerName)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var env cfEnvelope[json.RawMessage]
	if err := json.Unmarshal(raw, &env); err != nil {
		if resp.StatusCode >= 400 {
			return fmt.Errorf("DELETE %s failed (%d)", endpoint, resp.StatusCode)
		}
		return nil
	}
	if resp.StatusCode >= 400 || !env.Success {
		return formatCFError(http.MethodDelete, endpoint, resp.StatusCode, env.Errors)
	}
	return nil
}
