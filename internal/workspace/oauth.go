package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const cloudflareOAuthFilename = "cloudflare-oauth.json"

type CloudflareOAuthToken struct {
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	TokenType    string    `json:"tokenType,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	ExpiresAt    time.Time `json:"expiresAt,omitempty"`
	UpdatedAt    string    `json:"updatedAt"`
}

func (t CloudflareOAuthToken) Expired(now time.Time) bool {
	if t.ExpiresAt.IsZero() {
		return false
	}
	return !now.Add(60 * time.Second).Before(t.ExpiresAt)
}

var oauthMutex sync.Mutex

func CloudflareOAuthTokenPath() string {
	return filepath.Join(filepath.Dir(CredentialsPath()), cloudflareOAuthFilename)
}

func ReadCloudflareOAuthToken() (*CloudflareOAuthToken, error) {
	oauthMutex.Lock()
	defer oauthMutex.Unlock()
	root, err := credentialsRoot(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := ReadRegularFile(root, cloudflareOAuthFilename, 1024*1024)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var token CloudflareOAuthToken
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, fmt.Errorf("invalid Cloudflare OAuth token store")
	}
	if token.AccessToken == "" {
		return nil, nil
	}
	return &token, nil
}

func SaveCloudflareOAuthToken(token CloudflareOAuthToken) error {
	if token.AccessToken == "" {
		return fmt.Errorf("access token is required")
	}
	oauthMutex.Lock()
	defer oauthMutex.Unlock()
	root, err := credentialsRoot(true)
	if err != nil {
		return err
	}
	defer root.Close()
	token.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(root, cloudflareOAuthFilename, append(data, '\n'), 0600)
}

func DeleteCloudflareOAuthToken() error {
	oauthMutex.Lock()
	defer oauthMutex.Unlock()
	root, err := credentialsRoot(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Remove(cloudflareOAuthFilename); err != nil && !errors.Is(err, fs.ErrNotExist) && !os.IsNotExist(err) {
		return err
	}
	return nil
}
