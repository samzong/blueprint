package delivery

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

const (
	MaxWorkerNameLength = 54
	MaxStaticAssetBytes = 25 * 1024 * 1024
)

type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type AssetEntry struct {
	URLPath     string
	LocalPath   string
	Hash        string
	Size        int64
	ContentType string
}

func ValidateWorkerName(name string) error {
	if name == "" {
		return errors.New("worker name cannot be empty")
	}
	if len(name) > MaxWorkerNameLength {
		return fmt.Errorf("worker names must be at most %d characters; pass --name <shorter-name>", MaxWorkerNameLength)
	}
	if name[0] == '-' || name[len(name)-1] == '-' {
		return fmt.Errorf("worker name %q cannot start or end with a hyphen", name)
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return fmt.Errorf("worker name %q must contain only lowercase letters, digits, and hyphens", name)
		}
	}
	return nil
}

func DeriveWorkerName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("cannot derive a Worker name; pass --name <name>")
	}

	var b strings.Builder
	prevHyphen := false
	hasNonASCII := false
	hasUnicodeAlnum := false

	for _, r := range trimmed {
		if r > 0x7f {
			hasNonASCII = true
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			hasUnicodeAlnum = true
		}
		lr := unicode.ToLower(r)
		if (lr >= 'a' && lr <= 'z') || (lr >= '0' && lr <= '9') {
			b.WriteRune(lr)
			prevHyphen = false
		} else if !prevHyphen && b.Len() > 0 {
			b.WriteByte('-')
			prevHyphen = true
		}
	}

	ascii := strings.Trim(b.String(), "-")
	value := ascii
	if hasNonASCII && hasUnicodeAlnum {
		sum := sha256.Sum256([]byte(trimmed))
		digest := hex.EncodeToString(sum[:])[:8]
		if ascii != "" {
			value = ascii + "-" + digest
		} else {
			value = "artifact-" + digest
		}
	}

	if value == "" {
		return "", errors.New("cannot derive a Worker name; pass --name <name>")
	}

	if len(value) > MaxWorkerNameLength {
		sum := sha256.Sum256([]byte(value))
		suffix := hex.EncodeToString(sum[:])[:8]
		prefixMax := MaxWorkerNameLength - len(suffix) - 1
		prefix := strings.TrimRight(value[:prefixMax], "-")
		if prefix == "" {
			prefix = "w"
		}
		value = prefix + "-" + suffix
	}

	if err := ValidateWorkerName(value); err != nil {
		return "", err
	}
	return value, nil
}

func GenerateBasicAuthCredentials() (Credentials, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return Credentials{}, fmt.Errorf("generate basic auth password: %w", err)
	}
	return Credentials{
		Username: "viewer",
		Password: hex.EncodeToString(buf),
	}, nil
}

func canonicalPathForCheck(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return abs, nil
		}
		return "", err
	}
	return resolved, nil
}

func AssertSafeSiteDirectory(directory string) error {
	resolved, err := canonicalPathForCheck(directory)
	if err != nil {
		return err
	}

	var candidates []string
	if vol := filepath.VolumeName(resolved); vol != "" {
		candidates = append(candidates, vol+string(filepath.Separator))
	} else {
		candidates = append(candidates, string(filepath.Separator))
	}
	if tmpDir := os.TempDir(); tmpDir != "" {
		candidates = append(candidates, tmpDir)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			home,
			filepath.Join(home, "Downloads"),
			filepath.Join(home, "Desktop"),
			filepath.Join(home, "Documents"),
		)
	}

	for _, candidate := range candidates {
		c, err := canonicalPathForCheck(candidate)
		if err != nil {
			continue
		}
		if c == resolved {
			return fmt.Errorf("%s: broad system or personal directories cannot serve as a site root; move files into a dedicated subdirectory", directory)
		}
	}
	return nil
}

func computeAssetHash(content []byte, ext string) string {
	extNoDot := strings.TrimPrefix(ext, ".")
	encoded := base64.StdEncoding.EncodeToString(content)
	sum := sha256.Sum256([]byte(encoded + extNoDot))
	return hex.EncodeToString(sum[:])[:32]
}

func stageSingleAssetFile(srcFile, dstFile, urlPath string) (AssetEntry, error) {
	info, err := os.Lstat(srcFile)
	if err != nil {
		return AssetEntry{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return AssetEntry{}, fmt.Errorf("%s: symbolic links are not publishable site assets", srcFile)
	}
	if !info.Mode().IsRegular() {
		return AssetEntry{}, fmt.Errorf("%s: unsupported file type in site assets", srcFile)
	}
	if info.Size() > MaxStaticAssetBytes {
		return AssetEntry{}, fmt.Errorf("%s: file exceeds Cloudflare Workers Static Assets 25 MiB limit (%d bytes)", srcFile, info.Size())
	}

	f, err := os.Open(srcFile)
	if err != nil {
		return AssetEntry{}, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxStaticAssetBytes+1))
	if err != nil {
		return AssetEntry{}, err
	}
	if int64(len(data)) > MaxStaticAssetBytes {
		return AssetEntry{}, fmt.Errorf("%s: file exceeds Cloudflare Workers Static Assets 25 MiB limit (%d bytes)", srcFile, len(data))
	}

	if err := os.MkdirAll(filepath.Dir(dstFile), 0o755); err != nil {
		return AssetEntry{}, err
	}
	if err := os.WriteFile(dstFile, data, 0o644); err != nil {
		return AssetEntry{}, err
	}

	return AssetEntry{
		URLPath:     urlPath,
		LocalPath:   dstFile,
		Hash:        computeAssetHash(data, filepath.Ext(urlPath)),
		Size:        int64(len(data)),
		ContentType: contentTypeForPath(urlPath),
	}, nil
}

type StageDirectoryOptions struct {
	SkipTopLevel map[string]bool
}

func StageDirectory(srcDir, dstDir string) ([]AssetEntry, error) {
	return StageDirectoryWithOptions(srcDir, dstDir, StageDirectoryOptions{})
}

func StageDirectoryWithOptions(srcDir, dstDir string, opts StageDirectoryOptions) ([]AssetEntry, error) {
	srcInfo, err := os.Lstat(srcDir)
	if err != nil {
		return nil, err
	}
	if srcInfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s: symbolic links are not publishable site assets", srcDir)
	}
	if !srcInfo.IsDir() {
		return nil, fmt.Errorf("%s: site root is not a directory", srcDir)
	}
	if err := AssertSafeSiteDirectory(srcDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, err
	}

	var ignore *AssetsIgnore
	ignorePath := filepath.Join(srcDir, ".assetsignore")
	if info, lerr := os.Lstat(ignorePath); lerr == nil && info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		if raw, rerr := os.ReadFile(ignorePath); rerr == nil {
			ignore = ParseAssetsIgnore(raw)
		}
	}

	type dirPair struct {
		src string
		dst string
		rel string
	}

	stack := []dirPair{{src: srcDir, dst: dstDir, rel: ""}}
	var assets []AssetEntry

	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		entries, err := os.ReadDir(cur.src)
		if err != nil {
			return nil, err
		}

		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			if cur.rel == "" && opts.SkipTopLevel[name] {
				continue
			}

			srcPath := filepath.Join(cur.src, name)
			dstPath := filepath.Join(cur.dst, name)
			relPath := name
			if cur.rel != "" {
				relPath = cur.rel + "/" + name
			}

			info, err := os.Lstat(srcPath)
			if err != nil {
				return nil, err
			}
			if ignore != nil && ignore.Match(relPath, info.IsDir()) {
				continue
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%s: symbolic links are not publishable site assets", srcPath)
			}
			if info.IsDir() {
				if err := os.MkdirAll(dstPath, 0o755); err != nil {
					return nil, err
				}
				stack = append(stack, dirPair{src: srcPath, dst: dstPath, rel: relPath})
				continue
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("%s: unsupported file type in site assets", srcPath)
			}

			asset, err := stageSingleAssetFile(srcPath, dstPath, "/"+relPath)
			if err != nil {
				return nil, err
			}
			assets = append(assets, asset)
		}
	}

	sort.Slice(assets, func(i, j int) bool {
		return assets[i].URLPath < assets[j].URLPath
	})
	return assets, nil
}

func StageSingleFile(entryFile, dstDir string, includeLLMsTxt bool) ([]AssetEntry, error) {
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, err
	}

	indexAsset, err := stageSingleAssetFile(entryFile, filepath.Join(dstDir, "index.html"), "/index.html")
	if err != nil {
		return nil, err
	}
	assets := []AssetEntry{indexAsset}

	if includeLLMsTxt {
		baseDir := filepath.Dir(entryFile)
		for _, textFile := range []string{"llms.txt", "llms-full.txt"} {
			src := filepath.Join(baseDir, textFile)
			if _, err := os.Lstat(src); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return nil, err
			}
			asset, err := stageSingleAssetFile(src, filepath.Join(dstDir, textFile), "/"+textFile)
			if err != nil {
				return nil, err
			}
			assets = append(assets, asset)
		}
	}

	sort.Slice(assets, func(i, j int) bool {
		return assets[i].URLPath < assets[j].URLPath
	})
	return assets, nil
}
