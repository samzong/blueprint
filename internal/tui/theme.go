package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type Palette struct {
	Brand       lipgloss.Style
	Section     lipgloss.Style
	Name        lipgloss.Style
	Preset      lipgloss.Style
	Live        lipgloss.Style
	Auth        lipgloss.Style
	Error       lipgloss.Style
	Muted       lipgloss.Style
	Key         lipgloss.Style
	SelectedRow lipgloss.Style
	SelectedBar lipgloss.Style
	SurfaceBox  lipgloss.Style
	URL         lipgloss.Style
}

func DefaultPalette() Palette {
	return Palette{
		Brand:       lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#7571F9")),
		Section:     lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#7571F9")),
		Name:        lipgloss.NewStyle().Foreground(lipgloss.Color("#F25D94")),
		Preset:      lipgloss.NewStyle().Foreground(lipgloss.Color("#8B87FF")),
		Live:        lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")),
		Auth:        lipgloss.NewStyle().Foreground(lipgloss.Color("#F7B955")),
		Error:       lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5F87")),
		Muted:       lipgloss.NewStyle().Foreground(lipgloss.Color("#6C7086")),
		Key:         lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")),
		SelectedRow: lipgloss.NewStyle().Background(lipgloss.Color("#2A2A35")),
		SelectedBar: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F25D94")).Background(lipgloss.Color("#2A2A35")),
		SurfaceBox:  lipgloss.NewStyle().Background(lipgloss.Color("#2A2A35")).Padding(1, 2),
		URL:         lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")),
	}
}

func RenderStatusDot(p Palette, row ArtifactRow) string {
	switch {
	case !row.Selectable:
		return p.Error.Render("✕")
	case row.Status == "deployed (protected)":
		return p.Auth.Render("●")
	case row.Status == "deployed":
		return p.Live.Render("●")
	default:
		return p.Muted.Render("·")
	}
}

func RenderListTable(rows []ArtifactRow) string {
	p := DefaultPalette()
	var b strings.Builder
	b.WriteString("\n  ")
	b.WriteString(p.Section.Render("ARTIFACTS"))
	b.WriteString("  ")
	b.WriteString(p.Muted.Render(fmt.Sprintf("(%d)", len(rows))))
	b.WriteString("\n\n")
	if len(rows) == 0 {
		b.WriteString("  " + p.Muted.Render("No Artifacts found.") + "\n\n")
		return b.String()
	}

	labelW := len("ARTIFACT")
	presetW := len("PRESET")
	for _, r := range rows {
		if w := ansi.StringWidth(r.Label()); w > labelW {
			labelW = w
		}
		if w := ansi.StringWidth(r.Preset); w > presetW {
			presetW = w
		}
	}
	if labelW > 64 {
		labelW = 64
	}

	for _, r := range rows {
		dot := RenderStatusDot(p, r)
		dir, leaf := r.SplitLabel(labelW)
		var labelStyled string
		if !r.Selectable {
			labelStyled = p.Error.Render(dir + leaf)
		} else if dir != "" {
			labelStyled = p.Muted.Render(dir) + p.Name.Render(leaf)
		} else {
			labelStyled = p.Name.Render(leaf)
		}
		presetStyled := p.Preset.Render(r.Preset)
		if !r.Selectable {
			presetStyled = p.Error.Render(r.Preset)
		}
		var urlStyled string
		if r.Error != "" {
			urlStyled = p.Error.Render("error: " + r.Error)
		} else if r.URL != "" {
			urlStyled = p.URL.Render(r.URL)
			if r.Status == "deployed (protected)" {
				urlStyled += " " + p.Auth.Render("(auth)")
			}
		}

		b.WriteString("  ")
		b.WriteString(dot)
		b.WriteString(" ")
		b.WriteString(padRight(labelStyled, labelW))
		b.WriteString("  ")
		if urlStyled != "" {
			b.WriteString(padRight(presetStyled, presetW))
			b.WriteString("  ")
			b.WriteString(urlStyled)
		} else {
			b.WriteString(presetStyled)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	return b.String()
}

func RenderDeployStep(message string) string {
	p := DefaultPalette()
	return "  " + p.Brand.Render("·") + " " + p.Muted.Render(Line(message))
}

func RenderDeploySuccess(url string, copied bool, fresh bool, protected bool, user, pass string) string {
	p := DefaultPalette()
	var lines []string
	head := p.Live.Bold(true).Render("✓ Published") + " " + p.URL.Render(Line(url))
	if copied {
		head += "  " + p.Muted.Render("(copied)")
	}
	lines = append(lines, head)
	if fresh {
		lines = append(lines, "")
		lines = append(lines, p.Muted.Render("Basic Auth  ")+p.Auth.Render(Line(user))+p.Muted.Render(" / ")+p.Auth.Render(Line(pass)))
	} else if protected {
		lines = append(lines, p.Muted.Render("Basic Auth  enabled (run blueprint deploy credentials to view)"))
	}
	box := p.SurfaceBox.Render(strings.Join(lines, "\n"))
	return "\n  " + p.Section.Render("DEPLOYED") + "\n\n" + indentBlock(box, "  ") + "\n\n"
}

func RenderRemoved(worker string) string {
	p := DefaultPalette()
	return "\n  " + p.Live.Bold(true).Render("✓ Removed") + "  " + p.Name.Render(Line(worker)) + "\n\n"
}

func RenderCredentials(worker, account, user, pass, url string, legacyVersion string) string {
	p := DefaultPalette()
	lines := []string{
		p.Muted.Render("Worker    ") + p.Name.Render(Line(worker)),
		p.Muted.Render("Account   ") + Line(account),
		p.Muted.Render("Username  ") + p.Auth.Render(Line(user)),
		p.Muted.Render("Password  ") + p.Auth.Render(Line(pass)),
	}
	if url != "" {
		lines = append(lines, p.Muted.Render("URL       ")+p.URL.Render(Line(url)))
	}
	if legacyVersion != "" {
		lines = append(lines, "")
		lines = append(lines, p.Muted.Render("Source    .blueprint.json (v"+Line(legacyVersion)+"); redeploy to migrate to 0600 store"))
	}
	box := p.SurfaceBox.Render(strings.Join(lines, "\n"))
	return "\n  " + p.Section.Render("CREDENTIALS") + "\n\n" + indentBlock(box, "  ") + "\n\n"
}

func indentBlock(block, prefix string) string {
	parts := strings.Split(block, "\n")
	for i, part := range parts {
		parts[i] = prefix + part
	}
	return strings.Join(parts, "\n")
}
