package render

import (
	"fmt"
	"strings"

	"github.com/samzong/blueprint/internal/palette"
)

func evaluateContrastPairs(pairs []colorPair, viewport, mode, locale, slide, document string) []Diagnostic {
	var diagnostics []Diagnostic
	seen := map[string]struct{}{}
	for _, pair := range pairs {
		fgHex := strings.ToLower(strings.TrimSpace(pair.Foreground))
		bgHex := strings.ToLower(strings.TrimSpace(pair.Background))
		role := strings.ToLower(strings.TrimSpace(pair.Role))
		if role != "mark" {
			role = "text"
		}
		key := role + "|" + fgHex + "|" + bgHex + "|" + pair.Selector
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}

		fgRGB, err1 := palette.ParseHex(fgHex)
		bgRGB, err2 := palette.ParseHex(bgHex)
		if err1 != nil || err2 != nil {
			continue
		}
		linFg := palette.Linearize(fgRGB)
		linBg := palette.Linearize(bgRGB)
		ratio := palette.Contrast(linFg, linBg)
		_ = palette.OKLab(linFg)

		required := 4.5
		if role == "mark" {
			required = 3.0
		}
		if ratio < required {
			sample := strings.TrimSpace(pair.Sample)
			if len(sample) > 60 {
				sample = sample[:60]
			}
			diagnostics = append(diagnostics, Diagnostic{
				Code:      "low-contrast",
				Severity:  "error",
				Viewport:  viewport,
				Mode:      mode,
				Locale:    locale,
				Slide:     slide,
				Document:  document,
				Selector:  pair.Selector,
				Actual:    fmt.Sprintf("%.2f:1 (%s on %s)", ratio, fgHex, bgHex),
				Threshold: fmt.Sprintf(">= %.1f:1 (%s)", required, role),
				Message:   fmt.Sprintf("Insufficient %s contrast %.2f:1 (%s on %s) for %q", role, ratio, fgHex, bgHex, sample),
			})
		}
	}
	return diagnostics
}
