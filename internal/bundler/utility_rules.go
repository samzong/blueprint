package bundler

import (
	"strconv"
	"strings"
)

var fixedUtilities = map[string]string{
	"flex": "display:flex", "inline-flex": "display:inline-flex", "grid": "display:grid", "block": "display:block", "inline-block": "display:inline-block", "inline": "display:inline", "hidden": "display:none",
	"flex-col": "flex-direction:column", "flex-row": "flex-direction:row", "flex-col-reverse": "flex-direction:column-reverse", "flex-row-reverse": "flex-direction:row-reverse", "flex-wrap": "flex-wrap:wrap", "flex-nowrap": "flex-wrap:nowrap", "flex-1": "flex:1 1 0%", "flex-auto": "flex:1 1 auto", "flex-none": "flex:none", "grow": "flex-grow:1", "grow-0": "flex-grow:0", "shrink": "flex-shrink:1", "shrink-0": "flex-shrink:0",
	"relative": "position:relative", "absolute": "position:absolute", "fixed": "position:fixed", "sticky": "position:sticky", "static": "position:static",
	"font-sans": "font-family:var(--bp-font-sans)", "font-mono": "font-family:var(--bp-font-mono)", "font-normal": "font-weight:400", "font-medium": "font-weight:500", "font-semibold": "font-weight:600", "font-bold": "font-weight:700", "font-light": "font-weight:300", "font-extrabold": "font-weight:800",
	"text-left": "text-align:left", "text-center": "text-align:center", "text-right": "text-align:right", "text-justify": "text-align:justify", "uppercase": "text-transform:uppercase", "lowercase": "text-transform:lowercase", "capitalize": "text-transform:capitalize", "normal-case": "text-transform:none", "tabular-nums": "font-variant-numeric:tabular-nums", "truncate": "overflow:hidden;text-overflow:ellipsis;white-space:nowrap", "italic": "font-style:italic", "not-italic": "font-style:normal", "underline": "text-decoration-line:underline", "no-underline": "text-decoration-line:none", "antialiased": "-webkit-font-smoothing:antialiased;-moz-osx-font-smoothing:grayscale",
	"border": "border-width:1px", "border-0": "border-width:0", "border-2": "border-width:2px", "border-4": "border-width:4px", "border-8": "border-width:8px", "border-solid": "border-style:solid", "border-dashed": "border-style:dashed", "border-dotted": "border-style:dotted", "border-none": "border-style:none",
	"rounded": "border-radius:.25rem", "rounded-none": "border-radius:0", "rounded-sm": "border-radius:.125rem", "rounded-md": "border-radius:.375rem", "rounded-lg": "border-radius:.5rem", "rounded-xl": "border-radius:.75rem", "rounded-2xl": "border-radius:1rem", "rounded-3xl": "border-radius:1.5rem", "rounded-full": "border-radius:9999px",
	"shadow": "box-shadow:0 1px 3px #0000001a,0 1px 2px #0000001a", "shadow-sm": "box-shadow:0 1px 2px #0000000d", "shadow-md": "box-shadow:0 4px 6px -1px #0000001a,0 2px 4px -2px #0000001a", "shadow-lg": "box-shadow:0 10px 15px -3px #0000001a,0 4px 6px -4px #0000001a", "shadow-xl": "box-shadow:0 20px 25px -5px #0000001a,0 8px 10px -6px #0000001a", "shadow-2xl": "box-shadow:0 25px 50px -12px #00000040", "shadow-none": "box-shadow:none", "shadow-inner": "box-shadow:inset 0 2px 4px #0000000f",
	"transition": "transition-property:color,background-color,border-color,opacity,box-shadow,transform;transition-duration:150ms;transition-timing-function:cubic-bezier(.4,0,.2,1)", "transition-all": "transition-property:all;transition-duration:150ms", "transition-colors": "transition-property:color,background-color,border-color;transition-duration:150ms", "transition-opacity": "transition-property:opacity;transition-duration:150ms", "transition-transform": "transition-property:transform;transition-duration:150ms", "transition-none": "transition-property:none",
	"sr-only":             "position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border-width:0",
	"pointer-events-none": "pointer-events:none", "pointer-events-auto": "pointer-events:auto", "select-none": "user-select:none", "select-text": "user-select:text", "object-cover": "object-fit:cover", "object-contain": "object-fit:contain", "aspect-square": "aspect-ratio:1/1", "aspect-video": "aspect-ratio:16/9",
}

func utilityDeclaration(class string) string {
	if v := fixedUtilities[class]; v != "" {
		return v
	}
	negative := strings.HasPrefix(class, "-")
	raw := strings.TrimPrefix(class, "-")
	for _, spec := range []struct{ prefix, props string }{
		{"space-x-", "margin-left"}, {"space-y-", "margin-top"},
		{"px-", "padding-left,padding-right"}, {"py-", "padding-top,padding-bottom"}, {"pt-", "padding-top"}, {"pr-", "padding-right"}, {"pb-", "padding-bottom"}, {"pl-", "padding-left"}, {"p-", "padding"},
		{"mx-", "margin-left,margin-right"}, {"my-", "margin-top,margin-bottom"}, {"mt-", "margin-top"}, {"mr-", "margin-right"}, {"mb-", "margin-bottom"}, {"ml-", "margin-left"}, {"m-", "margin"},
		{"gap-x-", "column-gap"}, {"gap-y-", "row-gap"}, {"gap-", "gap"},
		{"inset-x-", "left,right"}, {"inset-y-", "top,bottom"}, {"inset-", "inset"}, {"top-", "top"}, {"right-", "right"}, {"bottom-", "bottom"}, {"left-", "left"},
	} {
		if strings.HasPrefix(raw, spec.prefix) {
			v := spacing(strings.TrimPrefix(raw, spec.prefix))
			if strings.Contains(spec.props, "top") || strings.Contains(spec.props, "left") || spec.props == "inset" || spec.props == "right" || spec.props == "bottom" {
				v = sizing(strings.TrimPrefix(raw, spec.prefix))
			}
			if v == "" {
				return ""
			}
			if negative {
				if strings.HasPrefix(spec.props, "padding") || strings.Contains(spec.props, "gap") || v == "auto" {
					return ""
				}
				v = "calc(" + v + " * -1)"
			}
			props := strings.Split(spec.props, ",")
			for i, p := range props {
				props[i] = p + ":" + v
			}
			return strings.Join(props, ";")
		}
	}
	if negative && !strings.HasPrefix(raw, "z-") {
		return ""
	}
	for _, prefix := range []string{"min-w-", "min-h-", "max-w-", "max-h-", "size-", "w-", "h-"} {
		if strings.HasPrefix(class, prefix) {
			value := strings.TrimPrefix(class, prefix)
			v := sizing(value)
			if value == "screen" && strings.Contains(prefix, "w-") {
				v = "100vw"
			}
			if prefix == "max-w-" {
				if x := map[string]string{"none": "none", "xs": "20rem", "sm": "24rem", "md": "28rem", "lg": "32rem", "xl": "36rem", "2xl": "42rem", "3xl": "48rem", "4xl": "56rem", "5xl": "64rem", "6xl": "72rem", "7xl": "80rem", "prose": "65ch", "screen-sm": "640px", "screen-md": "768px", "screen-lg": "1024px", "screen-xl": "1280px"}[value]; x != "" {
					v = x
				}
			}
			if v == "" {
				return ""
			}
			if prefix == "size-" {
				return "width:" + v + ";height:" + v
			}
			prop := map[string]string{"min-w-": "min-width", "min-h-": "min-height", "max-w-": "max-width", "max-h-": "max-height", "w-": "width", "h-": "height"}[prefix]
			return prop + ":" + v
		}
	}
	return detailedUtility(class)
}

func detailedUtility(class string) string {
	if strings.HasPrefix(class, "grid-cols-") {
		v := strings.TrimPrefix(class, "grid-cols-")
		if x := arbitrary(v); x != "" {
			return "grid-template-columns:" + x
		}
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 12 {
			return "grid-template-columns:repeat(" + v + ",minmax(0,1fr))"
		}
	}
	if strings.HasPrefix(class, "col-span-") {
		v := strings.TrimPrefix(class, "col-span-")
		if v == "full" {
			return "grid-column:1/-1"
		}
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 12 {
			return "grid-column:span " + v + "/span " + v
		}
	}
	for _, spec := range []struct {
		prefix, prop string
		values       map[string]string
	}{
		{"items-", "align-items", map[string]string{"start": "flex-start", "end": "flex-end", "center": "center", "baseline": "baseline", "stretch": "stretch"}},
		{"justify-", "justify-content", map[string]string{"start": "flex-start", "end": "flex-end", "center": "center", "between": "space-between", "around": "space-around", "evenly": "space-evenly"}},
		{"self-", "align-self", map[string]string{"auto": "auto", "start": "flex-start", "end": "flex-end", "center": "center", "stretch": "stretch"}},
		{"tracking-", "letter-spacing", map[string]string{"tighter": "-.05em", "tight": "-.025em", "normal": "0", "wide": ".025em", "wider": ".05em", "widest": ".1em"}},
		{"leading-", "line-height", map[string]string{"none": "1", "tight": "1.25", "snug": "1.375", "normal": "1.5", "relaxed": "1.625", "loose": "2"}},
		{"whitespace-", "white-space", map[string]string{"normal": "normal", "nowrap": "nowrap", "pre": "pre", "pre-line": "pre-line", "pre-wrap": "pre-wrap", "break-spaces": "break-spaces"}},
		{"backdrop-blur", "backdrop-filter", map[string]string{"": "blur(8px)", "-none": "blur(0)", "-sm": "blur(4px)", "-md": "blur(12px)", "-lg": "blur(16px)", "-xl": "blur(24px)", "-2xl": "blur(40px)", "-3xl": "blur(64px)"}},
	} {
		if strings.HasPrefix(class, spec.prefix) {
			key := strings.TrimPrefix(class, spec.prefix)
			if v := spec.values[key]; v != "" {
				return spec.prop + ":" + v
			}
			if v := arbitrary(key); v != "" {
				return spec.prop + ":" + v
			}
			if spec.prefix == "leading-" {
				if v := spacing(key); v != "" {
					return "line-height:" + v
				}
			}
		}
	}
	for _, prefix := range []string{"overflow-x-", "overflow-y-", "overflow-"} {
		if strings.HasPrefix(class, prefix) {
			v := strings.TrimPrefix(class, prefix)
			if contains([]string{"auto", "hidden", "clip", "visible", "scroll"}, v) {
				return strings.TrimSuffix(prefix, "-") + ":" + v
			}
		}
	}
	if strings.HasPrefix(class, "cursor-") {
		v := strings.TrimPrefix(class, "cursor-")
		if contains([]string{"auto", "default", "pointer", "wait", "text", "move", "help", "not-allowed", "grab", "grabbing", "crosshair"}, v) {
			return "cursor:" + v
		}
	}
	if strings.HasPrefix(class, "z-") || strings.HasPrefix(class, "-z-") {
		v := strings.TrimPrefix(strings.TrimPrefix(class, "-"), "z-")
		if v == "auto" {
			return "z-index:auto"
		}
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			if strings.HasPrefix(class, "-") {
				v = "-" + v
			}
			return "z-index:" + v
		}
	}
	for _, spec := range []struct{ prefix, prop string }{{"opacity-", "opacity"}, {"duration-", "transition-duration"}} {
		if strings.HasPrefix(class, spec.prefix) {
			v := strings.TrimPrefix(class, spec.prefix)
			if n, ok := number(v); ok {
				if spec.prefix == "opacity-" {
					if n > 100 {
						return ""
					}
					return "opacity:" + strconv.FormatFloat(n/100, 'f', -1, 64)
				}
				return spec.prop + ":" + v + "ms"
			}
			if v = arbitrary(v); v != "" {
				return spec.prop + ":" + v
			}
		}
	}
	for _, side := range []string{"t", "b", "l", "r"} {
		prefix := "border-" + side
		prop := "border-" + map[string]string{"t": "top", "b": "bottom", "l": "left", "r": "right"}[side] + "-width:"
		if class == prefix {
			return prop + "1px"
		}
		if strings.HasPrefix(class, prefix+"-") {
			v := strings.TrimPrefix(class, prefix+"-")
			if contains([]string{"0", "2", "4", "8"}, v) {
				return prop + v + "px"
			}
		}
	}
	if strings.HasPrefix(class, "rounded-[") {
		if v := arbitrary(strings.TrimPrefix(class, "rounded-")); v != "" {
			return "border-radius:" + v
		}
	}
	return colorUtility(class)
}

func contains(items []string, s string) bool {
	for _, item := range items {
		if s == item {
			return true
		}
	}
	return false
}
