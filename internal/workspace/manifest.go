package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
)

const ManifestFilename = ".blueprint.json"
const SchemaVersion = 1

type DeployCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type Deployment struct {
	Account     string             `json:"account"`
	Credentials *DeployCredentials `json:"credentials,omitempty"`
	Protected   *bool              `json:"protected,omitempty"`
	Provider    string             `json:"provider"`
	URL         string             `json:"url"`
	WorkerName  string             `json:"workerName"`
}

type ThemeRef struct {
	Version string            `json:"version,omitempty"`
	Assets  map[string]string `json:"assets,omitempty"`
	ID      string            `json:"id"`
	SHA256  string            `json:"sha256"`
}

type Manifest struct {
	SchemaVersion int          `json:"schemaVersion"`
	ProjectID     string       `json:"projectId"`
	Name          string       `json:"name"`
	Entry         string       `json:"entry"`
	CreatedWith   string       `json:"createdWith"`
	Kind          catalog.Kind `json:"kind,omitempty"`
	LegacyPreset  string       `json:"preset,omitempty"`
	Deployment    *Deployment  `json:"deployment"`
	Theme         *ThemeRef    `json:"theme,omitempty"`
}

type FoundProject struct {
	Root     string   `json:"root"`
	Manifest Manifest `json:"manifest"`
}

type RecordOptions struct {
	Theme      *ThemeRef
	ClearTheme bool
}

var themeIDPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$`)
var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var viteModuleStubPattern = regexp.MustCompile(`(?i)<script\b[^>]*\bsrc\s*=\s*["'](?:\.?/)?src/main\.(?:tsx|jsx|ts)["']`)

func ValidateThemeRef(ref *ThemeRef) error {
	if ref == nil {
		return nil
	}
	if !themeIDPattern.MatchString(ref.ID) || !digestPattern.MatchString(ref.SHA256) {
		return fmt.Errorf("invalid theme metadata")
	}
	if ref.ID == "default" || ref.ID == "none" {
		return fmt.Errorf("reserved theme id in snapshot metadata")
	}
	if ref.Version != "" && !IsValidSemVer(ref.Version) {
		return fmt.Errorf("invalid theme version")
	}
	for name, digest := range ref.Assets {
		if !strings.HasPrefix(name, "assets/theme/") || !filepath.IsLocal(filepath.FromSlash(name)) || path.Clean(name) != name || strings.ContainsAny(name, "\\:\x00") || !digestPattern.MatchString(digest) {
			return fmt.Errorf("invalid managed theme asset: %s", name)
		}
		for _, segment := range strings.Split(name, "/") {
			if strings.HasPrefix(segment, ".") {
				return fmt.Errorf("invalid managed theme asset: %s", name)
			}
		}
	}
	return nil
}

func normalizeManifest(m *Manifest) error {
	if m.SchemaVersion != SchemaVersion || m.ProjectID == "" || m.Name == "" || m.Entry == "" || m.CreatedWith == "" {
		return fmt.Errorf("invalid blueprint project metadata")
	}
	if !filepath.IsLocal(filepath.FromSlash(m.Entry)) {
		return fmt.Errorf("project entry must stay inside the project")
	}
	if m.Kind != "" {
		if !catalog.IsValidKind(string(m.Kind)) {
			return fmt.Errorf("invalid blueprint project metadata")
		}
		if m.LegacyPreset != "" {
			normalized, ok := catalog.NormalizeLegacyPreset(m.LegacyPreset)
			if !ok || normalized != m.Kind {
				return fmt.Errorf("invalid blueprint project metadata")
			}
		}
	} else {
		normalized, ok := catalog.NormalizeLegacyPreset(m.LegacyPreset)
		if !ok {
			return fmt.Errorf("invalid blueprint project metadata")
		}
		m.Kind = normalized
	}
	if m.Theme != nil {
		if err := ValidateThemeRef(m.Theme); err != nil {
			return err
		}
	}
	if d := m.Deployment; d != nil {
		u, err := url.Parse(d.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || d.Provider != "cloudflare-workers" || d.Account == "" || d.WorkerName == "" {
			return fmt.Errorf("invalid deployment: expected Cloudflare Workers and an HTTPS URL")
		}
		if d.Credentials != nil && (d.Credentials.Username == "" || d.Credentials.Password == "") {
			return fmt.Errorf("invalid deployment credentials")
		}
	}
	return nil
}

func ReadManifest(projectRoot string) (*Manifest, error) {
	root, err := OpenSafeRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readManifest(root)
}

func readManifest(root *os.Root) (*Manifest, error) {
	data, err := ReadRegularFile(root, ManifestFilename, 1024*1024)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, fmt.Errorf("%s: invalid JSON", ManifestFilename)
	}
	if _, exists := fields["deployment"]; !exists {
		return nil, fmt.Errorf("%s: missing deployment field", ManifestFilename)
	}
	var deployment map[string]json.RawMessage
	if err := json.Unmarshal(fields["deployment"], &deployment); err == nil {
		if raw, exists := deployment["protected"]; exists && string(raw) == "null" {
			return nil, fmt.Errorf("%s: invalid deployment", ManifestFilename)
		}
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("%s: invalid blueprint project metadata", ManifestFilename)
	}
	if err := normalizeManifest(&manifest); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFilename, err)
	}
	return &manifest, nil
}

func ResolveEffectiveSite(projectRoot string, manifest *Manifest) (string, string, string, error) {
	entryRel := "index.html"
	if manifest != nil && manifest.Entry != "" {
		entryRel = filepath.ToSlash(manifest.Entry)
	}
	defaultAbs := filepath.Join(projectRoot, filepath.FromSlash(entryRel))
	if manifest == nil || manifest.Kind != catalog.KindPage || entryRel != "index.html" {
		return projectRoot, entryRel, defaultAbs, nil
	}
	root, err := OpenSafeRoot(projectRoot)
	if err != nil {
		return projectRoot, entryRel, defaultAbs, nil
	}
	defer root.Close()
	raw, err := ReadRegularFile(root, "index.html", 64*1024)
	if err != nil {
		return projectRoot, entryRel, defaultAbs, nil
	}
	if !viteModuleStubPattern.Match(raw) {
		return projectRoot, entryRel, defaultAbs, nil
	}
	distInfo, err := root.Lstat(filepath.Join("dist", "index.html"))
	if err != nil || distInfo.Mode()&os.ModeSymlink != 0 || !distInfo.Mode().IsRegular() {
		return projectRoot, entryRel, defaultAbs, nil
	}
	if bytes.Contains(raw, []byte("data-blueprint-preset")) {
		return projectRoot, entryRel, defaultAbs, nil
	}
	distRoot := filepath.Join(projectRoot, "dist")
	return distRoot, "index.html", filepath.Join(distRoot, "index.html"), nil
}

func WriteManifest(projectRoot string, manifest *Manifest) error {
	if manifest == nil {
		return fmt.Errorf("manifest is required")
	}
	persisted := *manifest
	if err := normalizeManifest(&persisted); err != nil {
		return err
	}
	persisted.LegacyPreset = ""
	if manifest.Deployment != nil {
		deployment := *manifest.Deployment
		deployment.Credentials = nil
		persisted.Deployment = &deployment
	}
	data, err := json.MarshalIndent(&persisted, "", "  ")
	if err != nil {
		return err
	}
	root, err := OpenSafeRoot(projectRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	return AtomicWrite(root, ManifestFilename, append(data, '\n'), 0644)
}

func FindProject(target string) (*FoundProject, error) {
	abs, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s: project target must not be a symbolic link", target)
	}
	dir := abs
	if !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	for {
		manifest, err := ReadManifest(dir)
		if err == nil {
			return &FoundProject{Root: dir, Manifest: *manifest}, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, fmt.Errorf("%s not found for %s: %w", ManifestFilename, abs, fs.ErrNotExist)
		}
		dir = parent
	}
}

func RecordProject(projectRoot string, kind catalog.Kind, entry, createdWith string, options ...RecordOptions) (*Manifest, error) {
	if !catalog.IsValidKind(string(kind)) {
		return nil, fmt.Errorf("invalid blueprint project metadata")
	}
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, err
	}
	absEntry, err := filepath.Abs(entry)
	if err != nil {
		return nil, err
	}
	relativeEntry, err := filepath.Rel(root, absEntry)
	if err != nil || !filepath.IsLocal(relativeEntry) {
		return nil, fmt.Errorf("project entry must stay inside the project")
	}
	manifest, err := ReadManifest(root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if manifest != nil && manifest.Kind != kind {
		return nil, fmt.Errorf("%s: kind is %s, not %s", ManifestFilename, manifest.Kind, kind)
	}
	if manifest != nil && manifest.Deployment != nil && manifest.Deployment.Credentials != nil {
		return nil, fmt.Errorf("legacy deployment credentials must be migrated before updating the project (run \"blueprint deploy\")")
	}
	if manifest == nil {
		id := RandomID()
		manifest = &Manifest{
			SchemaVersion: SchemaVersion,
			ProjectID:     fmt.Sprintf("%s-%s-4%s-a%s-%s", id[:8], id[8:12], id[13:16], id[17:20], id[20:]),
			Name:          filepath.Base(root),
			Kind:          kind,
			CreatedWith:   createdWith,
		}
	}
	manifest.Entry = filepath.ToSlash(relativeEntry)
	if manifest.CreatedWith == "" {
		manifest.CreatedWith = createdWith
	}
	if len(options) > 1 {
		return nil, fmt.Errorf("expected at most one set of record options")
	}
	if len(options) == 1 {
		if options[0].ClearTheme {
			manifest.Theme = nil
		} else if options[0].Theme != nil {
			manifest.Theme = options[0].Theme
		}
	}
	if err := WriteManifest(root, manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

func RecordDeployment(projectRoot string, deployment Deployment) error {
	manifest, err := ReadManifest(projectRoot)
	if err != nil {
		return err
	}
	manifest.Deployment = &deployment
	return WriteManifest(projectRoot, manifest)
}

func ClearDeployment(projectRoot string) error {
	manifest, err := ReadManifest(projectRoot)
	if err != nil {
		return err
	}
	manifest.Deployment = nil
	return WriteManifest(projectRoot, manifest)
}

func ResolveProjectTarget(target string) (string, error) {
	project, err := FindProject(target)
	if err != nil {
		return "", err
	}
	_, _, entryAbs, err := ResolveEffectiveSite(project.Root, &project.Manifest)
	return entryAbs, err
}
