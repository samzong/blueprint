package themes

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/samzong/blueprint/internal/workspace"
)

const maxThemeBytes = 10 * 1024 * 1024
const maxThemeFiles = 64

type PackageResult struct {
	ID        string `json:"id"`
	Version   string `json:"version,omitempty"`
	SHA256    string `json:"sha256"`
	Directory string `json:"directory"`
	File      string `json:"file,omitempty"`
}

func packagePath(name string) bool {
	if !safeThemeFile(name) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return name == "THEME.md" || name == "theme.json" || strings.HasPrefix(name, "assets/") && allowedAsset(name)
}

func validatePackageFiles(files []ThemeFile) error {
	if len(files) > maxThemeFiles {
		return fmt.Errorf("theme exceeds 64 files")
	}
	seen := map[string]bool{}
	paths := map[string]string{}
	directories := map[string]bool{}
	total := 0
	for _, file := range files {
		name := file.RelativePath
		if !packagePath(name) {
			return fmt.Errorf("%s: unsupported package path", name)
		}
		folded := strings.ToLower(name)
		if seen[folded] {
			return fmt.Errorf("%s: duplicate or case-colliding path", name)
		}
		seen[folded] = true
		parts := strings.Split(name, "/")
		for i := range parts {
			prefix := strings.Join(parts[:i+1], "/")
			key := strings.ToLower(prefix)
			if previous, exists := paths[key]; exists && previous != prefix {
				return fmt.Errorf("%s: case-colliding directory path", name)
			}
			directory := i < len(parts)-1
			if previous, exists := directories[key]; exists && previous != directory {
				return fmt.Errorf("%s: file and directory path conflict", name)
			}
			paths[key], directories[key] = prefix, directory
		}
		total += len(file.Content)
		if total > maxThemeBytes {
			return fmt.Errorf("theme exceeds 10 MiB")
		}
		if (name == "THEME.md" || name == "theme.json") && len(file.Content) > maxMetadataBytes {
			return fmt.Errorf("%s exceeds 256 KiB", name)
		}
	}
	return nil
}

func packageTheme(files []ThemeFile, fallback, directory string) (*ValidatedTheme, error) {
	if err := validatePackageFiles(files); err != nil {
		return nil, err
	}
	contents := map[string][]byte{}
	for _, file := range files {
		contents[file.RelativePath] = file.Content
	}
	metadata, err := ParseMetadata(contents["theme.json"], contents["THEME.md"])
	if err != nil {
		return nil, err
	}
	id := metadata.ID
	if id == "" {
		id = fallback
	}
	if id == "" {
		return nil, fmt.Errorf("package must declare an id in theme.json or THEME.md")
	}
	return validateFiles(files, id, directory)
}

func LoadSourceTheme(directory string) (*ValidatedTheme, error) {
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	root, err := workspace.OpenSafeRoot(absolute)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var files []ThemeFile
	remaining := int64(maxThemeBytes)
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name == "." {
			return nil
		}
		if name != "THEME.md" && name != "theme.json" && name != "assets" && !strings.HasPrefix(name, "assets/") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s: symbolic links are not allowed", name)
		}
		if entry.IsDir() {
			for _, part := range strings.Split(name, "/") {
				if strings.HasPrefix(part, ".") || strings.EqualFold(part, "scripts") {
					return fmt.Errorf("%s: unsupported theme directory", name)
				}
			}
			return nil
		}
		if !packagePath(name) {
			return fmt.Errorf("%s: unsupported package path", name)
		}
		if len(files) >= maxThemeFiles {
			return fmt.Errorf("theme exceeds 64 files")
		}
		limit := remaining
		if limit > maxMetadataBytes && (name == "THEME.md" || name == "theme.json") {
			limit = maxMetadataBytes
		}
		content, err := workspace.ReadRegularFile(root, filepath.FromSlash(name), limit+1)
		if err != nil {
			return err
		}
		if int64(len(content)) > limit {
			return fmt.Errorf("%s: theme size limit exceeded", name)
		}
		remaining -= int64(len(content))
		files = append(files, ThemeFile{RelativePath: name, Content: content})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return packageTheme(files, filepath.Base(absolute), absolute)
}

func readPackage(filename string) (*ValidatedTheme, error) {
	absolute, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	root, err := workspace.OpenSafeRoot(filepath.Dir(absolute))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := workspace.ReadRegularFile(root, filepath.Base(absolute), maxThemeBytes)
	if err != nil {
		return nil, err
	}
	return readPackageBytes(data, absolute)
}

func readPackageBytes(data []byte, source string) (*ValidatedTheme, error) {
	if len(data) > maxThemeBytes {
		return nil, fmt.Errorf("theme exceeds 10 MiB")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	if len(archive.File) > maxThemeFiles {
		return nil, fmt.Errorf("theme exceeds 64 files")
	}
	var files []ThemeFile
	remaining := int64(maxThemeBytes)
	seen := map[string]bool{}
	for _, entry := range archive.File {
		if !packagePath(entry.Name) || !entry.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: unsupported package entry", entry.Name)
		}
		folded := strings.ToLower(entry.Name)
		if seen[folded] {
			return nil, fmt.Errorf("%s: duplicate or case-colliding path", entry.Name)
		}
		seen[folded] = true
		limit := remaining
		if limit > maxMetadataBytes && (entry.Name == "THEME.md" || entry.Name == "theme.json") {
			limit = maxMetadataBytes
		}
		reader, err := entry.Open()
		if err != nil {
			return nil, err
		}
		content, readErr := io.ReadAll(io.LimitReader(reader, limit+1))
		closeErr := reader.Close()
		if int64(len(content)) > limit {
			return nil, fmt.Errorf("%s: theme size limit exceeded", entry.Name)
		}
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		remaining -= int64(len(content))
		files = append(files, ThemeFile{RelativePath: entry.Name, Content: content})
	}
	return packageTheme(files, "", source)
}

func Pack(directory, output string) (*PackageResult, error) {
	theme, err := LoadSourceTheme(directory)
	if err != nil {
		return nil, err
	}
	if theme.Metadata.ID == "" {
		metadata := theme.Metadata
		metadata.ID = theme.ID
		content, err := json.MarshalIndent(metadata, "", "  ")
		if err != nil {
			return nil, err
		}
		found := false
		for i := range theme.Files {
			if theme.Files[i].RelativePath == "theme.json" {
				theme.Files[i].Content = append(content, '\n')
				found = true
			}
		}
		if !found {
			theme.Files = append(theme.Files, ThemeFile{RelativePath: "theme.json", Content: append(content, '\n')})
		}
	}
	theme, err = packageTheme(theme.Files, "", theme.Directory)
	if err != nil {
		return nil, err
	}
	sort.Slice(theme.Files, func(i, j int) bool { return theme.Files[i].RelativePath < theme.Files[j].RelativePath })
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, file := range theme.Files {
		header := &zip.FileHeader{Name: file.RelativePath, Method: zip.Deflate}
		header.SetModTime(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC))
		header.Modified = time.Time{}
		header.SetMode(0644)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(file.Content); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	if buffer.Len() > maxThemeBytes {
		return nil, fmt.Errorf("package exceeds 10 MiB")
	}
	if output == "" {
		output = theme.ID
		if theme.Metadata.Version != "" {
			output += "-" + theme.Metadata.Version
		}
		output += ".bptheme"
	}
	if filepath.Ext(output) != ".bptheme" {
		return nil, fmt.Errorf("output must use the .bptheme extension")
	}
	absolute, err := filepath.Abs(output)
	if err != nil {
		return nil, err
	}
	root, err := workspace.OpenSafeRoot(filepath.Dir(absolute))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := workspace.AtomicWrite(root, filepath.Base(absolute), buffer.Bytes(), 0644); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(buffer.Bytes())
	return &PackageResult{ID: theme.ID, Version: theme.Metadata.Version, SHA256: hex.EncodeToString(digest[:]), Directory: theme.Directory, File: absolute}, nil
}
