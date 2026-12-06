package prototype

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/workspace"
)

func sourceHash(project, output string) (string, error) {
	absProject, err := filepath.Abs(project)
	if err != nil {
		return "", err
	}
	excluded := output
	if excluded != "" {
		if !filepath.IsAbs(excluded) {
			excluded = filepath.Join(absProject, excluded)
		} else {
			excluded, err = filepath.Abs(excluded)
			if err != nil {
				return "", err
			}
		}
	}
	excludedInfo, excludedStatErr := os.Stat(excluded)
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return "", err
	}
	defer root.Close()
	hash := sha256.New()
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == "." {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == ".blueprint-bundle" || (d.Name() == ".bin" && filepath.Base(filepath.Dir(path)) == "node_modules") {
				return fs.SkipDir
			}
			if path == "dist" {
				return fs.SkipDir
			}
			return nil
		}
		if path == workspace.ManifestFilename || d.Name() == ".DS_Store" {
			return nil
		}
		absolute := filepath.Join(absProject, filepath.FromSlash(path))
		if path == "index.html" || (excluded != "" && absolute == filepath.Clean(excluded)) {
			return nil
		}
		if excludedStatErr == nil {
			if info, err := d.Info(); err == nil && os.SameFile(info, excludedInfo) {
				return nil
			}
		}
		data, err := workspace.ReadRegularFile(root, filepath.FromSlash(path), 0)
		if err != nil {
			return err
		}
		fmt.Fprintf(hash, "%s\x00%d\x00", path, len(data))
		hash.Write(data)
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func validateSources(project string) error {
	root, err := workspace.OpenSafeRoot(project)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, name := range []string{"index.html", "src/main.tsx", "src/App.tsx"} {
		if _, err := workspace.ReadRegularFile(root, name, 0); err != nil {
			return err
		}
	}
	err = fs.WalkDir(root.FS(), "src", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		data, err := workspace.ReadRegularFile(root, filepath.FromSlash(path), 0)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), "__PROJECT_") {
			return fmt.Errorf("%s: unresolved project tokens", path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	data, err := workspace.ReadRegularFile(root, "index.html", 0)
	if err != nil {
		return err
	}
	if strings.Contains(string(data), "__PROJECT_") {
		return fmt.Errorf("index.html: unresolved project tokens")
	}
	data, err = workspace.ReadRegularFile(root, "package.json", 0)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var manifest map[string]json.RawMessage
	if err := json.Unmarshal(data, &manifest); err != nil || manifest == nil {
		return fmt.Errorf("package.json: expected a JSON object")
	}
	if strings.Contains(string(data), "__PROJECT_") {
		return fmt.Errorf("package.json: unresolved project tokens")
	}
	return nil
}
