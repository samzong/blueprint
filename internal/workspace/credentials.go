package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type StoredCredentialRecord struct {
	DeployCredentials
	UpdatedAt string `json:"updatedAt"`
}

type StoredCredentialEntry struct {
	StoredCredentialRecord
	AccountID  string `json:"accountId"`
	WorkerName string `json:"workerName"`
}

type CredentialFilter struct {
	AccountID  string
	WorkerName string
}

var credentialMutex sync.Mutex

func CredentialsPath() string {
	if dir := strings.TrimSpace(os.Getenv("BLUEPRINT_STATE_DIR")); dir != "" {
		absolute, _ := filepath.Abs(dir)
		return filepath.Join(absolute, "credentials.json")
	}
	dir := strings.TrimSpace(os.Getenv("XDG_STATE_HOME"))
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	absolute, _ := filepath.Abs(dir)
	return filepath.Join(absolute, "blueprint", "credentials.json")
}

func CredentialKey(accountID, workerName string) (string, error) {
	for _, value := range []string{accountID, workerName} {
		if value == "" || strings.TrimSpace(value) != value || strings.ContainsAny(value, ":\x00\r\n") {
			return "", fmt.Errorf("invalid account id or Worker name for credential store")
		}
	}
	return accountID + ":" + workerName, nil
}

func credentialsRoot(create bool) (*os.Root, error) {
	dir := filepath.Dir(CredentialsPath())
	root, err := OpenSafeRoot(dir)
	if errors.Is(err, fs.ErrNotExist) && create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		root, err = OpenSafeRoot(dir)
	}
	if err != nil {
		return nil, err
	}
	if create {
		file, openErr := root.Open(".")
		if openErr != nil {
			root.Close()
			return nil, openErr
		}
		chmodErr := file.Chmod(0700)
		file.Close()
		if chmodErr != nil {
			root.Close()
			return nil, chmodErr
		}
	}
	return root, nil
}

func readCredentialStore(root *os.Root) (map[string]StoredCredentialRecord, error) {
	store := map[string]StoredCredentialRecord{}
	data, err := ReadRegularFile(root, "credentials.json", 16*1024*1024)
	if errors.Is(err, fs.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &store); err != nil || store == nil {
		return nil, fmt.Errorf("invalid credentials store")
	}
	for key, record := range store {
		parts := strings.Split(key, ":")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid credential record")
		}
		if _, err := CredentialKey(parts[0], parts[1]); err != nil || record.Username == "" || record.Password == "" || record.UpdatedAt == "" {
			return nil, fmt.Errorf("invalid credential record")
		}
	}
	return store, nil
}

func updateCredentialStore(update func(map[string]StoredCredentialRecord) bool) (string, error) {
	credentialMutex.Lock()
	defer credentialMutex.Unlock()
	root, err := credentialsRoot(true)
	if err != nil {
		return "", err
	}
	defer root.Close()
	store, err := readCredentialStore(root)
	if err != nil {
		return "", err
	}
	if !update(store) {
		return CredentialsPath(), nil
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return "", err
	}
	if err := AtomicWrite(root, "credentials.json", append(data, '\n'), 0600); err != nil {
		return "", err
	}
	return CredentialsPath(), nil
}

func SaveCredentials(accountID, workerName string, credentials DeployCredentials) (string, error) {
	key, err := CredentialKey(accountID, workerName)
	if err != nil {
		return "", err
	}
	if credentials.Username == "" || credentials.Password == "" {
		return "", fmt.Errorf("username and password are required")
	}
	return updateCredentialStore(func(store map[string]StoredCredentialRecord) bool {
		store[key] = StoredCredentialRecord{DeployCredentials: credentials, UpdatedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z")}
		return true
	})
}

func ReadCredentials(accountID, workerName string) (*DeployCredentials, error) {
	key, err := CredentialKey(accountID, workerName)
	if err != nil {
		return nil, err
	}
	root, err := credentialsRoot(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	store, err := readCredentialStore(root)
	if err != nil {
		return nil, err
	}
	record, exists := store[key]
	if !exists {
		return nil, nil
	}
	return &record.DeployCredentials, nil
}

func ListCredentials(filters ...CredentialFilter) ([]StoredCredentialEntry, error) {
	var filter CredentialFilter
	if len(filters) > 1 {
		return nil, fmt.Errorf("expected at most one credential filter")
	}
	if len(filters) == 1 {
		filter = filters[0]
	}
	entries := []StoredCredentialEntry{}
	root, err := credentialsRoot(false)
	if errors.Is(err, fs.ErrNotExist) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	store, err := readCredentialStore(root)
	if err != nil {
		return nil, err
	}
	for key, record := range store {
		account, worker, _ := strings.Cut(key, ":")
		if filter.AccountID != "" && filter.AccountID != account || filter.WorkerName != "" && filter.WorkerName != worker {
			continue
		}
		entries = append(entries, StoredCredentialEntry{StoredCredentialRecord: record, AccountID: account, WorkerName: worker})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].WorkerName == entries[j].WorkerName {
			return entries[i].AccountID < entries[j].AccountID
		}
		return entries[i].WorkerName < entries[j].WorkerName
	})
	return entries, nil
}

func DeleteCredentials(accountID, workerName string) error {
	key, err := CredentialKey(accountID, workerName)
	if err != nil {
		return err
	}
	_, err = updateCredentialStore(func(store map[string]StoredCredentialRecord) bool {
		_, exists := store[key]
		delete(store, key)
		return exists
	})
	return err
}
