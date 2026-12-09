package render

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/samzong/blueprint/internal/themes"
)

func (r *pageRunner) runPass(viewport string, width int, mode, locale, slide, document string) (domProbeOutput, error) {
	cfg := map[string]any{
		"viewportWidth":           width,
		"mode":                    mode,
		"checkCollapsedLandmarks": r.spec.Kind != "slides" && r.spec.Kind != "svg",
	}
	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		return domProbeOutput{}, err
	}

	var domOut domProbeOutput
	if err := r.evalIsolated("("+probeDOMScript+")("+string(cfgJSON)+")", &domOut); err != nil {
		return domProbeOutput{}, err
	}

	themeCfg := map[string]any{
		"expectedTokens": r.expectedThemeTokens(mode),
	}
	if r.spec.Theme != nil && r.spec.Theme.Metadata.Invariants != nil && !r.spec.Theme.Metadata.Invariants.IsEmpty() {
		themeCfg["invariants"] = r.spec.Theme.Metadata.Invariants
	}
	themeCfgJSON, err := json.Marshal(themeCfg)
	if err != nil {
		return domOut, err
	}
	var themeOut themeProbeOutput
	if err := r.evalIsolated("("+probeThemeScript+")("+string(themeCfgJSON)+")", &themeOut); err != nil {
		return domOut, err
	}
	domOut.SupportsDarkMedia = themeOut.SupportsDarkMedia

	if domOut.Overflows && r.spec.Kind != "slides" {
		sel := "html"
		actual := fmt.Sprintf("scrollWidth=%dpx", domOut.PageWidth)
		if domOut.OverflowCulprit != nil {
			sel = domOut.OverflowCulprit.Selector
			actual = fmt.Sprintf("scrollWidth=%dpx (%s right=%dpx)", domOut.PageWidth, sel, domOut.OverflowCulprit.Right)
		}
		r.tracker.addDiagnostic(Diagnostic{
			Code:      "horizontal-overflow",
			Severity:  "error",
			Viewport:  viewport,
			Mode:      mode,
			Locale:    locale,
			Slide:     slide,
			Document:  document,
			Selector:  sel,
			Actual:    actual,
			Threshold: fmt.Sprintf("<= %dpx", domOut.Viewport),
			Message:   fmt.Sprintf("Horizontal overflow at %s: %s exceeds viewport %dpx", viewport, actual, domOut.Viewport),
		})
	}

	for _, dup := range domOut.DuplicateIDs {
		r.tracker.addDiagnostic(Diagnostic{
			Code:     "duplicate-id",
			Severity: "error",
			Viewport: viewport,
			Mode:     mode,
			Locale:   locale,
			Slide:    slide,
			Document: document,
			Selector: dup.Selector,
			Actual:   dup.ID,
			Message:  fmt.Sprintf("Duplicate id attribute %q", dup.ID),
		})
	}

	for _, ctrl := range domOut.UnnamedControls {
		r.tracker.addDiagnostic(Diagnostic{
			Code:     "unnamed-control",
			Severity: "error",
			Viewport: viewport,
			Mode:     mode,
			Locale:   locale,
			Slide:    slide,
			Document: document,
			Selector: ctrl.Selector,
			Message:  fmt.Sprintf("Interactive <%s> control has no accessible name", ctrl.Tag),
		})
	}

	for _, inp := range domOut.UnlabeledInputs {
		r.tracker.addDiagnostic(Diagnostic{
			Code:     "unlabeled-input",
			Severity: "error",
			Viewport: viewport,
			Mode:     mode,
			Locale:   locale,
			Slide:    slide,
			Document: document,
			Selector: inp.Selector,
			Message:  fmt.Sprintf("Form control <%s> has no accessible label", inp.Tag),
		})
	}

	for _, lm := range domOut.CollapsedLandmarks {
		r.tracker.addDiagnostic(Diagnostic{
			Code:      "collapsed-landmark",
			Severity:  "error",
			Viewport:  viewport,
			Mode:      mode,
			Locale:    locale,
			Slide:     slide,
			Document:  document,
			Selector:  lm.Selector,
			Actual:    fmt.Sprintf("%.1fpx", lm.Height),
			Threshold: ">= 1px",
			Message:   fmt.Sprintf("Non-empty landmark %s collapsed to %.1fpx height", lm.Selector, lm.Height),
		})
	}

	for _, tok := range themeOut.MissingThemeTokens {
		r.tracker.addDiagnostic(Diagnostic{
			Code:     "theme-missing-token",
			Severity: "error",
			Viewport: viewport,
			Mode:     mode,
			Locale:   locale,
			Slide:    slide,
			Document: document,
			Selector: ":root",
			Actual:   "--" + tok + " unset",
			Message:  fmt.Sprintf("Active theme palette token --%s is not defined on :root", tok),
		})
	}

	r.evaluateThemeInvariants(themeOut.ThemeChecks, domOut.Typography, viewport, mode, locale, slide, document)

	for _, d := range evaluateContrastPairs(domOut.Pairs, viewport, mode, locale, slide, document) {
		r.tracker.addDiagnostic(d)
	}
	for _, u := range domOut.Unresolved {
		r.addUnverified(UnverifiedItem{
			Scope:    "contrast",
			Selector: u.Selector,
			Sample:   u.Sample,
			Reason:   strings.Join(u.Reasons, ", "),
			Viewport: viewport,
			Mode:     mode,
		})
	}

	svgCfgJSON, _ := json.Marshal(map[string]any{
		"viewportWidth":   width,
		"mode":            mode,
		"isStandaloneSVG": r.spec.Kind == "svg",
	})
	var svgOut svgProbeOutput
	if err := r.evalIsolated("("+probeSVGScript+")("+string(svgCfgJSON)+")", &svgOut); err != nil {
		return domOut, err
	}

	for _, entry := range svgOut.SVGChecks {
		for _, ov := range entry.SVGOverflows {
			kind := "SVG bounds"
			if ov.Clipped {
				kind = "clipPath bounds"
			}
			r.tracker.addDiagnostic(Diagnostic{
				Code:     "svg-text-overflow",
				Severity: "error",
				Viewport: viewport,
				Mode:     mode,
				Locale:   locale,
				Slide:    slide,
				Document: document,
				Selector: ov.Selector,
				Actual:   ov.Label,
				Message:  fmt.Sprintf("SVG <text> %q extends outside %s", ov.Label, kind),
			})
		}
		for _, col := range entry.TextOverlaps {
			r.tracker.addDiagnostic(Diagnostic{
				Code:     "svg-text-overlap",
				Severity: "error",
				Viewport: viewport,
				Mode:     mode,
				Locale:   locale,
				Slide:    slide,
				Document: document,
				Selector: col.Selector,
				Actual:   fmt.Sprintf("%q overlaps %q (%s)", col.First, col.Second, col.OtherSelector),
				Message:  fmt.Sprintf("SVG text collision: %q overlaps %q", col.First, col.Second),
			})
		}
		if width >= 1280 && !entry.IsDiagram && entry.ViewBoxWidth >= 200 && entry.MinScale != nil && entry.MaxScale != nil {
			if *entry.MinScale < 0.9 || *entry.MaxScale > 1.15 {
				r.tracker.addDiagnostic(Diagnostic{
					Code:      "svg-scale-out-of-range",
					Severity:  "error",
					Viewport:  viewport,
					Mode:      mode,
					Locale:    locale,
					Slide:     slide,
					Document:  document,
					Selector:  entry.Selector,
					Actual:    fmt.Sprintf("min=%.3f max=%.3f", *entry.MinScale, *entry.MaxScale),
					Threshold: "0.900..1.150",
					Message:   fmt.Sprintf("Desktop SVG text scale out of range (%.3f..%.3f; expected 0.900..1.150)", *entry.MinScale, *entry.MaxScale),
				})
			}
		}
	}

	for _, d := range evaluateContrastPairs(svgOut.Pairs, viewport, mode, locale, slide, document) {
		r.tracker.addDiagnostic(d)
	}
	for _, u := range svgOut.Unresolved {
		r.addUnverified(UnverifiedItem{
			Scope:    "svg-contrast",
			Selector: u.Selector,
			Sample:   u.Sample,
			Reason:   strings.Join(u.Reasons, ", "),
			Viewport: viewport,
			Mode:     mode,
		})
	}

	return domOut, nil
}

func (r *pageRunner) expectedThemeTokens(mode string) []string {
	if r.spec.Theme == nil || len(r.spec.Theme.Metadata.Palettes) == 0 {
		return nil
	}
	pal, ok := r.spec.Theme.Metadata.Palettes[mode]
	if !ok {
		pal, ok = r.spec.Theme.Metadata.Palettes["light"]
		if !ok {
			return nil
		}
	}
	seen := map[string]struct{}{}
	for _, group := range []map[string]string{pal.Surfaces, pal.Text, pal.Marks} {
		for k := range group {
			seen[k] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (r *pageRunner) evaluateThemeInvariants(checks themeChecksResult, stats typographyStats, viewport, mode, locale, slide, document string) {
	if r.spec.Theme == nil || r.spec.Theme.Metadata.Invariants == nil {
		return
	}
	inv := r.spec.Theme.Metadata.Invariants
	if inv.IsEmpty() {
		return
	}
	for _, missing := range checks.MissingLandmarks {
		r.tracker.addDiagnostic(Diagnostic{
			Code:     "theme-missing-landmark",
			Severity: "error",
			Viewport: viewport,
			Mode:     mode,
			Locale:   locale,
			Slide:    slide,
			Document: document,
			Selector: missing.Missing,
			Message:  fmt.Sprintf("THEME.md gap invariant (%s -> %s) cannot find visible selector %q", missing.From, missing.To, missing.Missing),
		})
	}
	for _, gap := range checks.GapResults {
		tooSmall := gap.Measured < gap.MinPx-0.5
		tooLarge := gap.MaxPx != nil && gap.Measured > *gap.MaxPx+0.5
		if tooSmall || tooLarge {
			bound := fmt.Sprintf(">= %.1fpx", gap.MinPx)
			if gap.MaxPx != nil {
				bound = fmt.Sprintf("%.1f..%.1fpx", gap.MinPx, *gap.MaxPx)
			}
			r.tracker.addDiagnostic(Diagnostic{
				Code:      "theme-gap-violation",
				Severity:  "error",
				Viewport:  viewport,
				Mode:      mode,
				Locale:    locale,
				Slide:     slide,
				Document:  document,
				Selector:  gap.From + " -> " + gap.To,
				Actual:    fmt.Sprintf("%.1fpx", gap.Measured),
				Threshold: bound,
				Message:   fmt.Sprintf("THEME.md %s gap (%s -> %s) measured %.1fpx, expected %s", gap.Axis, gap.From, gap.To, gap.Measured, bound),
			})
		}
	}
	for _, hit := range checks.ForbiddenMatches {
		r.tracker.addDiagnostic(Diagnostic{
			Code:     "theme-forbidden-element",
			Severity: "error",
			Viewport: viewport,
			Mode:     mode,
			Locale:   locale,
			Slide:    slide,
			Document: document,
			Selector: hit.Selector,
			Actual:   hit.Rule,
			Message:  fmt.Sprintf("Visible element %s matches forbidden THEME.md selector %q", hit.Selector, hit.Rule),
		})
	}
	for _, req := range checks.MissingRequired {
		r.tracker.addDiagnostic(Diagnostic{
			Code:     "theme-missing-element",
			Severity: "error",
			Viewport: viewport,
			Mode:     mode,
			Locale:   locale,
			Slide:    slide,
			Document: document,
			Selector: req,
			Message:  fmt.Sprintf("Required THEME.md selector %q matched no visible element", req),
		})
	}
	if inv.Typography != nil {
		r.evaluateThemeTypography(inv.Typography, stats, viewport, mode, locale, slide, document)
	}
}

func (r *pageRunner) evaluateThemeTypography(t *themes.TypographyInvariant, stats typographyStats, viewport, mode, locale, slide, document string) {
	if t.BodyMinPx != nil && stats.BodyFontSize < *t.BodyMinPx-0.25 {
		r.tracker.addDiagnostic(Diagnostic{
			Code:      "theme-typography-violation",
			Severity:  "error",
			Viewport:  viewport,
			Mode:      mode,
			Locale:    locale,
			Slide:     slide,
			Document:  document,
			Selector:  "body",
			Actual:    fmt.Sprintf("%.2fpx", stats.BodyFontSize),
			Threshold: fmt.Sprintf(">= %.2fpx", *t.BodyMinPx),
			Message:   fmt.Sprintf("Body font size %.2fpx is below THEME.md minimum %.2fpx", stats.BodyFontSize, *t.BodyMinPx),
		})
	}
	if t.BodyMaxPx != nil && stats.BodyFontSize > *t.BodyMaxPx+0.25 {
		r.tracker.addDiagnostic(Diagnostic{
			Code:      "theme-typography-violation",
			Severity:  "error",
			Viewport:  viewport,
			Mode:      mode,
			Locale:    locale,
			Slide:     slide,
			Document:  document,
			Selector:  "body",
			Actual:    fmt.Sprintf("%.2fpx", stats.BodyFontSize),
			Threshold: fmt.Sprintf("<= %.2fpx", *t.BodyMaxPx),
			Message:   fmt.Sprintf("Body font size %.2fpx exceeds THEME.md maximum %.2fpx", stats.BodyFontSize, *t.BodyMaxPx),
		})
	}
	if stats.BodyFontSize > 0 && stats.H1FontSize != nil {
		ratio := *stats.H1FontSize / stats.BodyFontSize
		if t.H1ToBodyMinRatio != nil && ratio < *t.H1ToBodyMinRatio-0.02 {
			r.tracker.addDiagnostic(Diagnostic{
				Code:      "theme-typography-violation",
				Severity:  "error",
				Viewport:  viewport,
				Mode:      mode,
				Locale:    locale,
				Slide:     slide,
				Document:  document,
				Selector:  "h1",
				Actual:    fmt.Sprintf("%.2fx", ratio),
				Threshold: fmt.Sprintf(">= %.2fx", *t.H1ToBodyMinRatio),
				Message:   fmt.Sprintf("H1/body ratio %.2fx is below THEME.md minimum %.2fx", ratio, *t.H1ToBodyMinRatio),
			})
		}
		if t.H1ToBodyMaxRatio != nil && ratio > *t.H1ToBodyMaxRatio+0.02 {
			r.tracker.addDiagnostic(Diagnostic{
				Code:      "theme-typography-violation",
				Severity:  "error",
				Viewport:  viewport,
				Mode:      mode,
				Locale:    locale,
				Slide:     slide,
				Document:  document,
				Selector:  "h1",
				Actual:    fmt.Sprintf("%.2fx", ratio),
				Threshold: fmt.Sprintf("<= %.2fx", *t.H1ToBodyMaxRatio),
				Message:   fmt.Sprintf("H1/body ratio %.2fx exceeds THEME.md maximum %.2fx", ratio, *t.H1ToBodyMaxRatio),
			})
		}
	}
	if stats.BodyFontSize > 0 && stats.H2FontSize != nil && t.H2ToBodyMinRatio != nil {
		ratio := *stats.H2FontSize / stats.BodyFontSize
		if ratio < *t.H2ToBodyMinRatio-0.02 {
			r.tracker.addDiagnostic(Diagnostic{
				Code:      "theme-typography-violation",
				Severity:  "error",
				Viewport:  viewport,
				Mode:      mode,
				Locale:    locale,
				Slide:     slide,
				Document:  document,
				Selector:  "h2",
				Actual:    fmt.Sprintf("%.2fx", ratio),
				Threshold: fmt.Sprintf(">= %.2fx", *t.H2ToBodyMinRatio),
				Message:   fmt.Sprintf("H2/body ratio %.2fx is below THEME.md minimum %.2fx", ratio, *t.H2ToBodyMinRatio),
			})
		}
	}
	if t.MaxDistinctSizes != nil && stats.DistinctFontSizeCount > *t.MaxDistinctSizes {
		r.tracker.addDiagnostic(Diagnostic{
			Code:      "theme-typography-violation",
			Severity:  "error",
			Viewport:  viewport,
			Mode:      mode,
			Locale:    locale,
			Slide:     slide,
			Document:  document,
			Selector:  "body",
			Actual:    fmt.Sprintf("%d sizes", stats.DistinctFontSizeCount),
			Threshold: fmt.Sprintf("<= %d sizes", *t.MaxDistinctSizes),
			Message:   fmt.Sprintf("Page uses %d distinct font sizes, exceeding THEME.md maximum %d", stats.DistinctFontSizeCount, *t.MaxDistinctSizes),
		})
	}
}
