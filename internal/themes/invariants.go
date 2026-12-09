package themes

import (
	"fmt"
	"math"
	"strings"
)

type GapInvariant struct {
	From  string   `json:"from"`
	To    string   `json:"to"`
	Axis  string   `json:"axis,omitempty"`
	MinPx float64  `json:"minPx"`
	MaxPx *float64 `json:"maxPx,omitempty"`
}

type TypographyInvariant struct {
	BodyMinPx        *float64 `json:"bodyMinPx,omitempty"`
	BodyMaxPx        *float64 `json:"bodyMaxPx,omitempty"`
	H1ToBodyMinRatio *float64 `json:"h1ToBodyMinRatio,omitempty"`
	H1ToBodyMaxRatio *float64 `json:"h1ToBodyMaxRatio,omitempty"`
	H2ToBodyMinRatio *float64 `json:"h2ToBodyMinRatio,omitempty"`
	MaxDistinctSizes *int     `json:"maxDistinctSizes,omitempty"`
}

type ThemeInvariants struct {
	Typography         *TypographyInvariant `json:"typography,omitempty"`
	DesktopGaps        []GapInvariant       `json:"desktopGaps,omitempty"`
	NarrowGaps         []GapInvariant       `json:"narrowGaps,omitempty"`
	ForbiddenSelectors []string             `json:"forbiddenSelectors,omitempty"`
	RequiredSelectors  []string             `json:"requiredSelectors,omitempty"`
}

func (inv *ThemeInvariants) IsEmpty() bool {
	if inv == nil {
		return true
	}
	return inv.Typography == nil &&
		len(inv.DesktopGaps) == 0 &&
		len(inv.NarrowGaps) == 0 &&
		len(inv.ForbiddenSelectors) == 0 &&
		len(inv.RequiredSelectors) == 0
}

func parseThemeInvariants(raw string) (*ThemeInvariants, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("invariants must be a non-empty JSON object")
	}
	var inv ThemeInvariants
	if err := decodeObject([]byte(trimmed), &inv); err != nil {
		return nil, fmt.Errorf("invariants: %w", err)
	}
	if err := validateThemeInvariants(&inv); err != nil {
		return nil, err
	}
	return &inv, nil
}

func validateThemeInvariants(inv *ThemeInvariants) error {
	if inv == nil {
		return nil
	}
	if inv.Typography != nil {
		t := inv.Typography
		if err := validatePositiveBound("typography.bodyMinPx", t.BodyMinPx); err != nil {
			return err
		}
		if err := validatePositiveBound("typography.bodyMaxPx", t.BodyMaxPx); err != nil {
			return err
		}
		if t.BodyMinPx != nil && t.BodyMaxPx != nil && *t.BodyMinPx > *t.BodyMaxPx {
			return fmt.Errorf("invariants: typography.bodyMinPx must not exceed bodyMaxPx")
		}
		if err := validatePositiveBound("typography.h1ToBodyMinRatio", t.H1ToBodyMinRatio); err != nil {
			return err
		}
		if err := validatePositiveBound("typography.h1ToBodyMaxRatio", t.H1ToBodyMaxRatio); err != nil {
			return err
		}
		if t.H1ToBodyMinRatio != nil && t.H1ToBodyMaxRatio != nil && *t.H1ToBodyMinRatio > *t.H1ToBodyMaxRatio {
			return fmt.Errorf("invariants: typography.h1ToBodyMinRatio must not exceed h1ToBodyMaxRatio")
		}
		if err := validatePositiveBound("typography.h2ToBodyMinRatio", t.H2ToBodyMinRatio); err != nil {
			return err
		}
		if t.MaxDistinctSizes != nil && *t.MaxDistinctSizes < 1 {
			return fmt.Errorf("invariants: typography.maxDistinctSizes must be at least 1")
		}
	}
	for _, group := range []struct {
		name string
		gaps []GapInvariant
	}{
		{"desktopGaps", inv.DesktopGaps},
		{"narrowGaps", inv.NarrowGaps},
	} {
		for i := range group.gaps {
			g := &group.gaps[i]
			g.From = strings.TrimSpace(g.From)
			g.To = strings.TrimSpace(g.To)
			g.Axis = strings.ToLower(strings.TrimSpace(g.Axis))
			if g.From == "" || g.To == "" {
				return fmt.Errorf("invariants: %s[%d] requires non-empty from and to selectors", group.name, i)
			}
			if g.Axis != "" && g.Axis != "vertical" && g.Axis != "horizontal" {
				return fmt.Errorf("invariants: %s[%d].axis must be vertical or horizontal", group.name, i)
			}
			if math.IsNaN(g.MinPx) || math.IsInf(g.MinPx, 0) || g.MinPx < 0 {
				return fmt.Errorf("invariants: %s[%d].minPx must be finite and non-negative", group.name, i)
			}
			if g.MaxPx != nil {
				if math.IsNaN(*g.MaxPx) || math.IsInf(*g.MaxPx, 0) || *g.MaxPx < g.MinPx {
					return fmt.Errorf("invariants: %s[%d].maxPx must be finite and >= minPx", group.name, i)
				}
			}
		}
	}
	for i, sel := range inv.ForbiddenSelectors {
		trimmed := strings.TrimSpace(sel)
		if trimmed == "" {
			return fmt.Errorf("invariants: forbiddenSelectors[%d] must not be empty", i)
		}
		inv.ForbiddenSelectors[i] = trimmed
	}
	for i, sel := range inv.RequiredSelectors {
		trimmed := strings.TrimSpace(sel)
		if trimmed == "" {
			return fmt.Errorf("invariants: requiredSelectors[%d] must not be empty", i)
		}
		inv.RequiredSelectors[i] = trimmed
	}
	return nil
}

func validatePositiveBound(field string, value *float64) error {
	if value == nil {
		return nil
	}
	if math.IsNaN(*value) || math.IsInf(*value, 0) || *value <= 0 {
		return fmt.Errorf("invariants: %s must be finite and positive", field)
	}
	return nil
}
