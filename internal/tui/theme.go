package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/samzong/blueprint/internal/themes"
)

type Palette struct {
	Brand       lipgloss.Style
	Section     lipgloss.Style
	Name        lipgloss.Style
	Kind        lipgloss.Style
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
		Kind:        lipgloss.NewStyle().Foreground(lipgloss.Color("#8B87FF")),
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
	kindW := len("KIND")
	for _, r := range rows {
		if w := ansi.StringWidth(r.Label()); w > labelW {
			labelW = w
		}
		if w := ansi.StringWidth(r.Kind); w > kindW {
			kindW = w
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
		kindStyled := p.Kind.Render(r.Kind)
		if !r.Selectable {
			kindStyled = p.Error.Render(r.Kind)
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
			b.WriteString(padRight(kindStyled, kindW))
			b.WriteString("  ")
			b.WriteString(urlStyled)
		} else {
			b.WriteString(kindStyled)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	return b.String()
}

type ThemeRow struct {
	Entry   themes.ThemeListEntry
	ID      string
	TagText string
	Kind    string
	Mode    string
	Version string
	Detail  string
	Default bool
	Valid   bool
}

func cleanInline(value string) string {
	return strings.Join(strings.Fields(Text(value, true)), " ")
}

func truncateEllipsis(value string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if ansi.StringWidth(value) <= maxWidth {
		return value
	}
	if maxWidth == 1 {
		return "…"
	}
	cut := ansi.Truncate(value, maxWidth, "…")
	if strings.HasSuffix(cut, " …") {
		return strings.TrimSuffix(cut, " …") + "…"
	}
	return cut
}

func NewThemeRow(entry themes.ThemeListEntry) ThemeRow {
	id := Line(strings.TrimSpace(entry.ID))
	var tags []string
	if entry.Scope == themes.ThemeScopeProject {
		tags = append(tags, "project")
	}
	if entry.Default {
		tags = append(tags, "default")
	}
	tagText := ""
	if len(tags) > 0 {
		tagText = "(" + strings.Join(tags, ", ") + ")"
	}
	kind := "all"
	mode := "-"
	version := "-"
	detail := ""
	if !entry.Valid {
		kind = "invalid"
		errText := cleanInline(entry.Error)
		if errText != "" {
			detail = "error: " + errText
		} else {
			detail = "error: invalid theme"
		}
	} else {
		if entry.Kind != nil && strings.TrimSpace(*entry.Kind) != "" {
			kind = Line(strings.TrimSpace(*entry.Kind))
		}
		if entry.Mode != nil && strings.TrimSpace(*entry.Mode) != "" {
			mode = Line(strings.TrimSpace(*entry.Mode))
		}
		if entry.Version != nil && strings.TrimSpace(*entry.Version) != "" {
			version = Line(strings.TrimSpace(*entry.Version))
		}
		if entry.Description != nil {
			detail = cleanInline(*entry.Description)
		}
	}
	return ThemeRow{
		Entry:   entry,
		ID:      id,
		TagText: tagText,
		Kind:    kind,
		Mode:    mode,
		Version: version,
		Detail:  detail,
		Default: entry.Default,
		Valid:   entry.Valid,
	}
}

func ThemeRows(entries []themes.ThemeListEntry) []ThemeRow {
	rows := make([]ThemeRow, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, NewThemeRow(entry))
	}
	return rows
}

func (r ThemeRow) Label() string {
	if r.TagText == "" {
		return r.ID
	}
	if r.ID == "" {
		return r.TagText
	}
	return r.ID + " " + r.TagText
}

func RenderThemeStatusDot(p Palette, row ThemeRow) string {
	switch {
	case !row.Valid:
		return p.Error.Render("✕")
	case row.Default:
		return p.Live.Render("●")
	default:
		return p.Muted.Render("·")
	}
}

func RenderThemeTable(rows []ThemeRow, width int) string {
	if width <= 0 {
		width = 100
	}
	p := DefaultPalette()
	var b strings.Builder
	b.WriteString("\n  ")
	b.WriteString(p.Section.Render("THEMES"))
	b.WriteString("  ")
	b.WriteString(p.Muted.Render(fmt.Sprintf("(%d)", len(rows))))
	b.WriteString("\n\n")
	if len(rows) == 0 {
		b.WriteString("  " + p.Muted.Render("No Themes installed.") + "\n\n")
		return b.String()
	}

	labelW, kindW, modeW, verW := 1, 1, 1, 1
	for _, r := range rows {
		if w := ansi.StringWidth(r.Label()); w > labelW {
			labelW = w
		}
		if w := ansi.StringWidth(r.Kind); w > kindW {
			kindW = w
		}
		if w := ansi.StringWidth(r.Mode); w > modeW {
			modeW = w
		}
		if w := ansi.StringWidth(r.Version); w > verW {
			verW = w
		}
	}
	if labelW > 48 {
		labelW = 48
	}
	if kindW > 16 {
		kindW = 16
	}
	if modeW > 12 {
		modeW = 12
	}
	if verW > 20 {
		verW = 20
	}

	used := 4 + labelW + 2 + kindW + 2 + modeW + 2 + verW
	availDetail := width - used - 2

	for _, r := range rows {
		dot := RenderThemeStatusDot(p, r)
		var labelStyled string
		switch {
		case !r.Valid:
			labelStyled = p.Error.Render(truncateEllipsis(r.Label(), labelW))
		case r.TagText == "":
			labelStyled = p.Name.Render(truncateEllipsis(r.ID, labelW))
		case ansi.StringWidth(r.Label()) <= labelW:
			labelStyled = p.Name.Render(r.ID) + " " + p.Muted.Render(r.TagText)
		default:
			idBudget := labelW - 1 - ansi.StringWidth(r.TagText)
			if idBudget >= 4 {
				labelStyled = p.Name.Render(truncateEllipsis(r.ID, idBudget)) + " " + p.Muted.Render(r.TagText)
			} else {
				labelStyled = p.Name.Render(truncateEllipsis(r.Label(), labelW))
			}
		}

		kindText := truncateEllipsis(r.Kind, kindW)
		kindStyled := p.Kind.Render(kindText)
		if !r.Valid {
			kindStyled = p.Error.Render(kindText)
		}
		modeStyled := p.Muted.Render(truncateEllipsis(r.Mode, modeW))
		verStyled := p.Muted.Render(truncateEllipsis(r.Version, verW))

		var detailStyled string
		if r.Detail != "" && availDetail >= 4 {
			d := truncateEllipsis(r.Detail, availDetail)
			if !r.Valid {
				detailStyled = p.Error.Render(d)
			} else {
				detailStyled = p.Muted.Render(d)
			}
		}

		b.WriteString("  ")
		b.WriteString(dot)
		b.WriteString(" ")
		b.WriteString(padRight(labelStyled, labelW))
		b.WriteString("  ")
		b.WriteString(padRight(kindStyled, kindW))
		b.WriteString("  ")
		b.WriteString(padRight(modeStyled, modeW))
		b.WriteString("  ")
		if detailStyled != "" {
			b.WriteString(padRight(verStyled, verW))
			b.WriteString("  ")
			b.WriteString(detailStyled)
		} else {
			b.WriteString(verStyled)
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
