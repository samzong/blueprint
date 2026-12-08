package themes

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/samzong/blueprint/internal/palette"
	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
)

type ModePalette struct {
	Surfaces map[string]string `json:"surfaces"`
	Text     map[string]string `json:"text"`
	Marks    map[string]string `json:"marks,omitempty"`
}

type ThemeContrastPair struct {
	Color        string  `json:"color"`
	Contrast     float64 `json:"contrast"`
	Mode         string  `json:"mode"`
	Pass         bool    `json:"pass"`
	Required     float64 `json:"required"`
	Role         string  `json:"role"`
	Surface      string  `json:"surface"`
	SurfaceColor string  `json:"surfaceColor"`
	Token        string  `json:"token"`
}

type ThemeContrastReport struct {
	Failures []string            `json:"failures"`
	Pairs    []ThemeContrastPair `json:"pairs"`
	Pass     bool                `json:"pass"`
}

var tokenPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)
var cssFence = regexp.MustCompile("(?is)```[ \\t]*css\\b[^\\n]*\\r?\\n(.*?)```")
var cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
var importantSuffix = regexp.MustCompile(`(?i)\s*!important\s*$`)
var darkSelector = regexp.MustCompile(`(?i)data-theme\s*=\s*["']?dark["']?|\.dark\b`)
var lightSelector = regexp.MustCompile(`(?i)data-theme\s*=\s*["']?light["']?|\.light\b`)
var darkMedia = regexp.MustCompile(`(?i)prefers-color-scheme\s*:\s*dark`)
var lightMedia = regexp.MustCompile(`(?i)prefers-color-scheme\s*:\s*light`)

func normalizeHex(value string) (string, error) {
	value = strings.TrimSpace(value)
	if _, err := palette.ParseHex(value); err != nil {
		return "", err
	}
	if len(value) == 4 {
		value = string([]byte{'#', value[1], value[1], value[2], value[2], value[3], value[3]})
	}
	return strings.ToLower(value), nil
}

func validateModePalette(colors ModePalette) error {
	if len(colors.Surfaces) == 0 || len(colors.Text) == 0 {
		return fmt.Errorf("theme.json: palette surfaces and text must contain at least one color token")
	}
	for _, group := range []map[string]string{colors.Surfaces, colors.Text, colors.Marks} {
		for token, value := range group {
			if !tokenPattern.MatchString(token) {
				return fmt.Errorf("theme.json: invalid palette token name")
			}
			normalized, err := normalizeHex(value)
			if err != nil {
				return err
			}
			group[token] = normalized
		}
	}
	return nil
}

func stripNot(selector string) string {
	var out strings.Builder
	for i := 0; i < len(selector); {
		if strings.HasPrefix(strings.ToLower(selector[i:]), ":not(") {
			i += 5
			depth := 1
			for i < len(selector) && depth > 0 {
				if selector[i] == '(' {
					depth++
				} else if selector[i] == ')' {
					depth--
				}
				i++
			}
		} else {
			out.WriteByte(selector[i])
			i++
		}
	}
	return out.String()
}

func cssVariables(markdown string, styles ...string) (map[string]map[string]string, []string) {
	variables := map[string]map[string]string{"default": {}, "light": {}, "dark": {}}
	conflicts := []string{}
	for _, block := range cssFence.FindAllStringSubmatch(markdown, -1) {
		styles = append(styles, block[1])
	}
	for _, style := range styles {
		parser := css.NewParser(parse.NewInputString(style), false)
		stack := []string{"default"}
		for {
			grammar, _, data := parser.Next()
			if grammar == css.ErrorGrammar {
				if parser.Err() != nil {
					break
				}
				continue
			}
			mode := stack[len(stack)-1]
			var text strings.Builder
			for _, token := range parser.Values() {
				text.Write(token.Data)
			}
			switch grammar {
			case css.BeginAtRuleGrammar:
				if strings.EqualFold(string(data), "@media") {
					dark, light := darkMedia.MatchString(text.String()), lightMedia.MatchString(text.String())
					if dark && !light {
						mode = "dark"
					} else if light && !dark {
						mode = "light"
					}
				}
				stack = append(stack, mode)
			case css.BeginRulesetGrammar:
				selector := stripNot(text.String())
				dark, light := darkSelector.MatchString(selector), lightSelector.MatchString(selector)
				if dark && !light {
					mode = "dark"
				} else if light && !dark {
					mode = "light"
				}
				stack = append(stack, mode)
			case css.EndAtRuleGrammar, css.EndRulesetGrammar:
				if len(stack) > 1 {
					stack = stack[:len(stack)-1]
				}
			case css.CustomPropertyGrammar:
				value := importantSuffix.ReplaceAllString(cssComment.ReplaceAllString(text.String(), ""), "")
				value, err := normalizeHex(value)
				if err != nil {
					continue
				}
				key := strings.TrimPrefix(string(data), "--")
				if previous, exists := variables[mode][key]; exists && previous != value {
					conflicts = append(conflicts, fmt.Sprintf("Theme CSS defines conflicting values for --%s in %s CSS", key, mode))
				}
				variables[mode][key] = value
			}
		}
	}
	return variables, conflicts
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func checkPaletteContrasts(palettes map[string]ModePalette, style string, assets ...string) *ThemeContrastReport {
	variables, conflicts := cssVariables(style, assets...)
	report := &ThemeContrastReport{Failures: conflicts, Pairs: []ThemeContrastPair{}}
	for _, mode := range []string{"light", "dark"} {
		colors, exists := palettes[mode]
		if !exists {
			continue
		}
		for _, surface := range sortedKeys(colors.Surfaces) {
			background, _ := palette.ParseHex(colors.Surfaces[surface])
			for _, role := range []string{"text", "mark"} {
				group, required := colors.Text, 4.5
				if role == "mark" {
					group, required = colors.Marks, 3
				}
				for _, token := range sortedKeys(group) {
					color, _ := palette.ParseHex(group[token])
					ratio := palette.Contrast(palette.Linearize(color), palette.Linearize(background))
					pass := ratio >= required
					report.Pairs = append(report.Pairs, ThemeContrastPair{Color: group[token], Contrast: ratio, Mode: mode, Pass: pass, Required: required, Role: role, Surface: surface, SurfaceColor: colors.Surfaces[surface], Token: token})
					if !pass {
						report.Failures = append(report.Failures, fmt.Sprintf("%s %s.%s on surfaces.%s contrast %.3f < %g:1", mode, role, token, surface, ratio, required))
					}
				}
			}
		}
		for _, group := range []map[string]string{colors.Surfaces, colors.Text, colors.Marks} {
			for _, token := range sortedKeys(group) {
				cssHex, exists := variables[mode][token]
				if !exists {
					cssHex, exists = variables["default"][token]
				}
				if exists && cssHex != group[token] {
					report.Failures = append(report.Failures, fmt.Sprintf("%s token --%s differs between theme.json and Theme CSS", mode, token))
				}
			}
		}
	}
	report.Pass = len(report.Failures) == 0
	return report
}

func PaletteTokenCSS(palettes map[string]ModePalette) string {
	var out strings.Builder
	_, hasLight := palettes["light"]
	for _, mode := range []string{"light", "dark"} {
		palette, ok := palettes[mode]
		if !ok {
			continue
		}
		wrapDarkMedia := mode == "dark" && hasLight
		if wrapDarkMedia {
			out.WriteString("@media(prefers-color-scheme:dark){")
		}
		out.WriteString(":where(:root){")
		values := map[string]string{}
		for _, group := range []map[string]string{palette.Surfaces, palette.Text, palette.Marks} {
			for key, value := range group {
				values[key] = value
			}
		}
		for _, role := range []string{"bg", "surface", "fg", "muted", "border", "accent"} {
			if value, ok := values[role]; ok {
				if _, explicit := values["bp-"+role]; !explicit {
					values["bp-"+role] = value
				}
			}
		}
		for _, pair := range [][2]string{{"surface", "bg"}, {"muted", "fg"}, {"border", "fg"}} {
			role, fallback := pair[0], pair[1]
			if _, explicit := values["bp-"+role]; !explicit {
				if value, ok := values["bp-"+fallback]; ok {
					values["bp-"+role] = value
				}
			}
		}
		for _, key := range sortedKeys(values) {
			out.WriteString("--" + key + ":" + values[key] + ";")
		}
		out.WriteString("}")
		if wrapDarkMedia {
			out.WriteString("}")
		}
	}
	return out.String()
}
