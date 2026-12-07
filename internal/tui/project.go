package tui

import (
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/samzong/blueprint/internal/workspace"
)

type ArtifactRow struct {
	Summary     workspace.ProjectSummary
	Name        string
	Preset      string
	Theme       string
	Status      string
	DisplayPath string
	URL         string
	Error       string
	Selectable  bool
}

func DisplayPath(root, path string) string {
	displayPath := path
	if root != "" && path != "" {
		if rel, err := filepath.Rel(root, path); err == nil && rel != "" && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			displayPath = rel
		}
	}
	return Line(filepath.ToSlash(displayPath))
}

func ProjectRow(root string, p workspace.ProjectSummary) ArtifactRow {
	errText := Line(strings.TrimSpace(p.Error))
	name := Line(strings.TrimSpace(p.Name))
	if name == "" {
		base := filepath.Base(p.Path)
		if base == "" || base == string(filepath.Separator) {
			base = "."
		}
		name = Line(base)
	}
	preset := Line(strings.TrimSpace(p.Preset))
	if preset == "" {
		if errText != "" {
			preset = "invalid"
		} else {
			preset = "-"
		}
	}
	theme := "default"
	if errText != "" {
		theme = "-"
	} else if p.Theme != nil && strings.TrimSpace(*p.Theme) != "" {
		theme = Line(strings.TrimSpace(*p.Theme))
	} else if p.CustomStyle {
		theme = "custom"
	}
	status := "local"
	if errText != "" {
		status = "error"
	} else if p.Deployed {
		if p.Protected != nil && *p.Protected {
			status = "deployed (protected)"
		} else {
			status = "deployed"
		}
	}
	displayPath := DisplayPath(root, p.Path)
	url := ""
	if p.URL != nil {
		url = Line(strings.TrimSpace(*p.URL))
	}
	return ArtifactRow{
		Summary:     p,
		Name:        name,
		Preset:      preset,
		Theme:       theme,
		Status:      status,
		DisplayPath: displayPath,
		URL:         url,
		Error:       errText,
		Selectable:  errText == "",
	}
}

func ProjectRows(root string, projects []workspace.ProjectSummary) []ArtifactRow {
	rows := make([]ArtifactRow, 0, len(projects))
	for _, p := range projects {
		rows = append(rows, ProjectRow(root, p))
	}
	return rows
}

func (r ArtifactRow) Label() string {
	p := r.DisplayPath
	if p == "" || p == "." {
		return r.Name
	}
	idx := strings.LastIndex(p, "/")
	if idx < 0 {
		if strings.EqualFold(p, r.Name) {
			return r.Name
		}
		return p
	}
	leaf := p[idx+1:]
	if strings.EqualFold(leaf, r.Name) {
		return p[:idx+1] + r.Name
	}
	return p
}

func (r ArtifactRow) SplitLabel(maxWidth int) (string, string) {
	label := r.Label()
	if maxWidth > 0 && ansi.StringWidth(label) > maxWidth {
		label = truncatePathLeft(label, maxWidth)
	}
	idx := strings.LastIndex(label, "/")
	if idx < 0 {
		return "", label
	}
	return label[:idx+1], label[idx+1:]
}

func truncatePathLeft(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}
	runes := []rune(s)
	idx := len(runes)
	width := 1
	for idx > 0 {
		w := ansi.StringWidth(string(runes[idx-1]))
		if width+w > maxWidth {
			break
		}
		width += w
		idx--
	}
	tail := string(runes[idx:])
	if slash := strings.Index(tail, "/"); slash > 0 && slash+1 < len(tail) {
		candidate := "…" + tail[slash:]
		if ansi.StringWidth(candidate) <= maxWidth {
			return candidate
		}
	}
	return "…" + tail
}

func (r ArtifactRow) MetaLine() string {
	if r.Error != "" {
		return "Error: " + r.Error
	}
	parts := make([]string, 0, 3)
	if r.URL != "" {
		parts = append(parts, r.URL)
		if r.Status == "deployed (protected)" {
			parts = append(parts, "auth")
		}
	}
	if r.Theme != "" && r.Theme != "default" && r.Theme != "-" {
		parts = append(parts, r.Theme)
	}
	return strings.Join(parts, "  ·  ")
}

func (r ArtifactRow) ListURL() string {
	if r.Error != "" {
		return "error: " + r.Error
	}
	if r.URL != "" && r.Status == "deployed (protected)" {
		return r.URL + " (auth)"
	}
	return r.URL
}

func (r ArtifactRow) Matches(filter string) bool {
	query := strings.ToLower(strings.TrimSpace(filter))
	if query == "" {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{
		r.Name,
		r.Preset,
		r.Theme,
		r.Status,
		r.DisplayPath,
		r.Summary.Path,
		r.URL,
		r.Error,
	}, " "))
	return strings.Contains(haystack, query)
}
