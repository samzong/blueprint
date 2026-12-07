package tui

import (
	"path/filepath"
	"strings"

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
	displayPath := p.Path
	if root != "" && p.Path != "" {
		if rel, err := filepath.Rel(root, p.Path); err == nil && rel != "" && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			displayPath = rel
		}
	}
	displayPath = Line(displayPath)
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
