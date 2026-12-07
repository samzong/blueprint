package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"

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
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}

type Manifest struct {
	SchemaVersion int              `json:"schemaVersion"`
	ProjectID     string           `json:"projectId"`
	Name          string           `json:"name"`
	Entry         string           `json:"entry"`
	CreatedWith   string           `json:"createdWith"`
	Preset        catalog.PresetID `json:"preset"`
	Deployment    *Deployment      `json:"deployment"`
	Theme         *ThemeRef        `json:"theme,omitempty"`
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

func IsVisualPreset(p catalog.PresetID) bool {
	switch p {
	case catalog.PresetHTML, catalog.PresetSlides, catalog.PresetPitch, catalog.PresetBriefing, catalog.PresetArchive:
		return true
	}
	return false
}

func isKnownManifestPreset(p catalog.PresetID) bool {
	return catalog.IsValidPreset(string(p)) || catalog.IsRetiredPreset(string(p))
}

func supportsManifestTheme(p catalog.PresetID) bool {
	if IsVisualPreset(p) {
		return true
	}
	switch p {
	case "prototype-lite", "prototype-full", "dossier":
		return true
	}
	return false
}

func IsLegacyBuiltInTheme(id string) bool {
	switch id {
	case "dify-x", "paper-mint", "briefing", "win98-web":
		return true
	}
	return false
}

func ValidateThemeRef(ref *ThemeRef) error {
	if ref == nil {
		return nil
	}
	if !themeIDPattern.MatchString(ref.ID) || !digestPattern.MatchString(ref.SHA256) {
		return fmt.Errorf("invalid theme metadata")
	}
	if IsLegacyBuiltInTheme(ref.ID) || ref.ID == "default" || ref.ID == "none" || ref.ID == "html-workbench" {
		return fmt.Errorf("reserved theme id in snapshot metadata")
	}
	return nil
}

func validateManifest(m *Manifest) error {
	if m.SchemaVersion != SchemaVersion || m.ProjectID == "" || m.Name == "" || m.Entry == "" || m.CreatedWith == "" || !isKnownManifestPreset(m.Preset) {
		return fmt.Errorf("invalid blueprint project metadata")
	}
	if !filepath.IsLocal(filepath.FromSlash(m.Entry)) {
		return fmt.Errorf("project entry must stay inside the project")
	}
	if m.Theme != nil {
		if !supportsManifestTheme(m.Preset) {
			return fmt.Errorf("theme metadata requires a visual Preset")
		}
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
		for _, key := range []string{"protected", "credentials"} {
			if raw, exists := deployment[key]; exists && string(raw) == "null" {
				return nil, fmt.Errorf("%s: invalid deployment", ManifestFilename)
			}
		}
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("%s: invalid blueprint project metadata", ManifestFilename)
	}
	if err := validateManifest(&manifest); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFilename, err)
	}
	return &manifest, nil
}

func ReadCompatibleManifest(projectRoot string, preset catalog.PresetID) (*Manifest, error) {
	manifest, err := ReadManifest(projectRoot)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if manifest.Preset != preset {
		return nil, fmt.Errorf("%s: preset is %s, not %s", ManifestFilename, manifest.Preset, preset)
	}
	return manifest, nil
}

func WriteManifest(projectRoot string, manifest *Manifest) error {
	if manifest == nil {
		return fmt.Errorf("manifest is required")
	}
	if err := validateManifest(manifest); err != nil {
		return err
	}
	persisted := *manifest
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

func RecordProject(projectRoot string, preset catalog.PresetID, entry, createdWith string, options ...RecordOptions) (*Manifest, error) {
	if !catalog.IsValidPreset(string(preset)) {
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
	manifest, err := ReadCompatibleManifest(root, preset)
	if err != nil {
		return nil, err
	}
	if manifest != nil && manifest.Deployment != nil && manifest.Deployment.Credentials != nil {
		return nil, fmt.Errorf("legacy deployment credentials must be migrated before updating the project")
	}
	if manifest == nil {
		id := RandomID()
		manifest = &Manifest{SchemaVersion: SchemaVersion, ProjectID: fmt.Sprintf("%s-%s-4%s-a%s-%s", id[:8], id[8:12], id[13:16], id[17:20], id[20:]), Name: filepath.Base(root), Preset: preset, CreatedWith: createdWith}
	}
	manifest.Entry = filepath.ToSlash(relativeEntry)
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
	IndexProjectPath(root)
	return manifest, nil
}

func RecordDeployment(projectRoot string, deployment Deployment) error {
	manifest, err := ReadManifest(projectRoot)
	if err != nil {
		return err
	}
	deployment.Credentials = nil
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
	return filepath.Join(project.Root, filepath.FromSlash(project.Manifest.Entry)), nil
}
