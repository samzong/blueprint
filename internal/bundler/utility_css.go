package bundler

import (
	"sort"
	"strconv"
	"strings"
	"unicode"

	blueprint "github.com/samzong/blueprint"
)

var baseTokens = func() string {
	data, _ := blueprint.EmbeddedAssetsFS.ReadFile("assets/runtime/tokens.css")
	return "@layer blueprint-base,blueprint-utilities;\n@layer blueprint-base {" + strings.ReplaceAll(string(data), ":root", ":where(:root)") + `
:where(:root){--bp-bg:var(--bg,#fff);--bp-surface:var(--bg-subtle,#fafafa);--bp-fg:var(--fg,#0a0a0a);--bp-muted:var(--fg-muted,#525252);--bp-border:var(--border,#e7e7e7);--bp-accent:var(--accent,#2563eb);--bp-font-sans:var(--font-sans,system-ui,sans-serif);--bp-font-mono:var(--font-mono,ui-monospace,monospace);--bp-radius:.5rem}
:where(*,*::before,*::after){box-sizing:border-box;border-width:0;border-style:solid;border-color:var(--bp-border)}
:where(body){margin:0;font-family:var(--bp-font-sans);color:var(--bp-fg);background:var(--bp-bg);line-height:1.5}
:where(button,input,textarea,select){font:inherit;color:inherit}
:where(img,svg,video){max-width:100%;vertical-align:middle}
}
`
}()

func BaseTokensCSS() string { return baseTokens }

type utilityRule struct {
	class, css string
	order      int
}

func EmitUtilityCSS(sources ...[]byte) string {
	candidates := map[string]bool{}
	for _, source := range sources {
		start, depth := 0, 0
		for i := 0; i <= len(source); i++ {
			end := i == len(source)
			if !end {
				c := source[i]
				if c == '[' && (depth > 0 || i > start && source[i-1] == '-') {
					depth++
				} else if c == ']' && depth > 0 {
					depth--
				} else {
					end = depth == 0 && (c <= ' ' || strings.ContainsRune("\"'`<>=(){}[];,|&+", rune(c)))
				}
			}
			if end {
				if i > start {
					candidates[string(source[start:i])] = true
				}
				start, depth = i+1, 0
			}
		}
	}
	rules := make([]utilityRule, 0, len(candidates))
	for class := range candidates {
		if css, order := renderUtility(class); css != "" {
			rules = append(rules, utilityRule{class, css, order})
		}
	}
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].order != rules[j].order {
			return rules[i].order < rules[j].order
		}
		return rules[i].class < rules[j].class
	})
	var out strings.Builder
	if len(rules) == 0 {
		return ""
	}
	out.WriteString("@layer blueprint-utilities{\n")
	for _, rule := range rules {
		out.WriteString(rule.css)
		out.WriteByte('\n')
	}
	out.WriteString("}\n")
	return out.String()
}

func splitVariants(class string) []string {
	var parts []string
	start, depth := 0, 0
	for i, r := range class {
		if r == '[' {
			depth++
		}
		if r == ']' {
			depth--
		}
		if r == ':' && depth == 0 {
			parts = append(parts, class[start:i])
			start = i + 1
		}
	}
	return append(parts, class[start:])
}

func renderUtility(class string) (string, int) {
	parts := splitVariants(class)
	declarations := utilityDeclaration(parts[len(parts)-1])
	if declarations == "" {
		return "", 0
	}
	selector, suffix, order := "."+escapeClass(class), "", 0
	media := []string{}
	for _, variant := range parts[:len(parts)-1] {
		switch variant {
		case "sm", "md", "lg", "xl", "2xl":
			width := map[string]int{"sm": 640, "md": 768, "lg": 1024, "xl": 1280, "2xl": 1536}[variant]
			media = append(media, "(min-width:"+strconv.Itoa(width)+"px)")
			if width*100 > order {
				order = width * 100
			}
		case "hover", "focus", "active", "disabled", "focus-visible":
			suffix += ":" + variant
			order += map[string]int{"hover": 1, "focus": 2, "focus-visible": 3, "active": 4, "disabled": 5}[variant]
		case "dark":
			media = append(media, "(prefers-color-scheme:dark)")
			order += 10
		default:
			return "", 0
		}
	}
	selector += suffix
	if strings.HasPrefix(parts[len(parts)-1], "space-x-") || strings.HasPrefix(parts[len(parts)-1], "space-y-") {
		selector += ">:not([hidden])~:not([hidden])"
	}
	rule := selector + "{" + declarations + "}"
	if len(media) > 0 {
		rule = "@media " + strings.Join(media, " and ") + "{" + rule + "}"
	}
	return rule, order
}

func escapeClass(s string) string {
	var out strings.Builder
	for i, r := range s {
		if i == 0 && r >= '0' && r <= '9' {
			out.WriteByte('\\')
			out.WriteString(strconv.FormatInt(int64(r), 16))
			out.WriteByte(' ')
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			out.WriteRune(r)
		} else {
			out.WriteByte('\\')
			out.WriteRune(r)
		}
	}
	return out.String()
}

func arbitrary(s string) string {
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return ""
	}
	s = strings.ReplaceAll(s[1:len(s)-1], "_", " ")
	if s == "" || strings.ContainsAny(s, ";{}<>@\\\n\r") || strings.Contains(s, "/"+"*") || strings.Contains(s, "*"+"/") {
		return ""
	}
	depth := 0
	for _, c := range s {
		if c == '(' {
			depth++
		}
		if c == ')' {
			depth--
		}
		if depth < 0 {
			return ""
		}
	}
	if depth != 0 || strings.ContainsAny(s, "[]\"'") {
		return ""
	}
	return s
}

func number(s string) (float64, bool) {
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && n >= 0 && n < 100000 && !strings.ContainsAny(s, "eE+NaInf")
}

func spacing(s string) string {
	if v := arbitrary(s); v != "" {
		return v
	}
	if s == "px" {
		return "1px"
	}
	if s == "auto" {
		return "auto"
	}
	if n, ok := number(s); ok {
		if n == 0 {
			return "0"
		}
		return strconv.FormatFloat(n/4, 'f', -1, 64) + "rem"
	}
	return ""
}

func sizing(s string) string {
	if v := map[string]string{"full": "100%", "screen": "100vh", "min": "min-content", "max": "max-content", "fit": "fit-content", "auto": "auto"}[s]; v != "" {
		return v
	}
	if a, b, ok := strings.Cut(s, "/"); ok {
		n, okN := number(a)
		d, okD := number(b)
		if okN && okD && d > 0 {
			return strconv.FormatFloat(n/d*100, 'f', -1, 64) + "%"
		}
	}
	return spacing(s)
}
