package bundler

import (
	"strconv"
	"strings"
)

var paletteRows = map[string]string{
	"slate":   "f8fafc f1f5f9 e2e8f0 cbd5e1 94a3b8 64748b 475569 334155 1e293b 0f172a 020617",
	"gray":    "f9fafb f3f4f6 e5e7eb d1d5db 9ca3af 6b7280 4b5563 374151 1f2937 111827 030712",
	"zinc":    "fafafa f4f4f5 e4e4e7 d4d4d8 a1a1aa 71717a 52525b 3f3f46 27272a 18181b 09090b",
	"neutral": "fafafa f5f5f5 e5e5e5 d4d4d4 a3a3a3 737373 525252 404040 262626 171717 0a0a0a",
	"red":     "fef2f2 fee2e2 fecaca fca5a5 f87171 ef4444 dc2626 b91c1c 991b1b 7f1d1d 450a0a",
	"amber":   "fffbeb fef3c7 fde68a fcd34d fbbf24 f59e0b d97706 b45309 92400e 78350f 451a03",
	"yellow":  "fefce8 fef9c3 fef08a fde047 facc15 eab308 ca8a04 a16207 854d0e 713f12 422006",
	"emerald": "ecfdf5 d1fae5 a7f3d0 6ee7b7 34d399 10b981 059669 047857 065f46 064e3b 022c22",
	"green":   "f0fdf4 dcfce7 bbf7d0 86efac 4ade80 22c55e 16a34a 15803d 166534 14532d 052e16",
	"teal":    "f0fdfa ccfbf1 99f6e4 5eead4 2dd4bf 14b8a6 0d9488 0f766e 115e59 134e4a 042f2e",
	"cyan":    "ecfeff cffafe a5f3fc 67e8f9 22d3ee 06b6d4 0891b2 0e7490 155e75 164e63 083344",
	"sky":     "f0f9ff e0f2fe bae6fd 7dd3fc 38bdf8 0ea5e9 0284c7 0369a1 075985 0c4a6e 082f49",
	"blue":    "eff6ff dbeafe bfdbfe 93c5fd 60a5fa 3b82f6 2563eb 1d4ed8 1e40af 1e3a8a 172554",
	"indigo":  "eef2ff e0e7ff c7d2fe a5b4fc 818cf8 6366f1 4f46e5 4338ca 3730a3 312e81 1e1b4b",
	"violet":  "f5f3ff ede9fe ddd6fe c4b5fd a78bfa 8b5cf6 7c3aed 6d28d9 5b21b6 4c1d95 2e1065",
	"purple":  "faf5ff f3e8ff e9d5ff d8b4fe c084fc a855f7 9333ea 7e22ce 6b21a8 581c87 3b0764",
	"rose":    "fff1f2 ffe4e6 fecdd3 fda4af fb7185 f43f5e e11d48 be123c 9f1239 881337 4c0519",
}

var utilityColors = func() map[string]string {
	out := map[string]string{"white": "#fff", "black": "#000", "transparent": "transparent", "current": "currentColor", "inherit": "inherit"}
	shades := []string{"50", "100", "200", "300", "400", "500", "600", "700", "800", "900", "950"}
	for name, row := range paletteRows {
		for i, color := range strings.Fields(row) {
			out[name+"-"+shades[i]] = "#" + color
		}
	}
	return out
}()

func colorUtility(class string) string {
	for _, prefix := range []string{"bg-", "text-", "border-", "ring-"} {
		if !strings.HasPrefix(class, prefix) {
			continue
		}
		value := strings.TrimPrefix(class, prefix)
		if prefix == "text-" {
			if v := map[string]string{"xs": ".75rem;line-height:1rem", "sm": ".875rem;line-height:1.25rem", "base": "1rem;line-height:1.5rem", "lg": "1.125rem;line-height:1.75rem", "xl": "1.25rem;line-height:1.75rem", "2xl": "1.5rem;line-height:2rem", "3xl": "1.875rem;line-height:2.25rem", "4xl": "2.25rem;line-height:2.5rem", "5xl": "3rem;line-height:1", "6xl": "3.75rem;line-height:1"}[value]; v != "" {
				return "font-size:" + v
			}
		}
		if prefix == "ring-" && contains([]string{"0", "1", "2", "4", "8"}, value) {
			return "box-shadow:0 0 0 " + value + "px var(--bp-ring,var(--bp-accent))"
		}
		color, opacity := value, ""
		if index := strings.LastIndex(value, "/"); index >= 0 && strings.Count(value[:index], "[") == strings.Count(value[:index], "]") {
			color, opacity = value[:index], value[index+1:]
		}
		v := utilityColors[color]
		if strings.HasPrefix(color, "bp-") && contains([]string{"bg", "surface", "fg", "muted", "border", "accent"}, strings.TrimPrefix(color, "bp-")) {
			v = "var(--" + color + ")"
		}
		if a := arbitrary(color); a != "" {
			if prefix == "text-" && (strings.HasSuffix(a, "px") || strings.HasSuffix(a, "rem") || strings.HasSuffix(a, "em") || strings.HasPrefix(a, "clamp(")) {
				return "font-size:" + a
			}
			v = a
		}
		if v == "" {
			return ""
		}
		if opacity != "" {
			n, ok := number(opacity)
			if !ok || n > 100 {
				return ""
			}
			v = "color-mix(in srgb," + v + " " + strconv.FormatFloat(n, 'f', -1, 64) + "%,transparent)"
		}
		if prefix == "ring-" {
			return "--bp-ring:" + v
		}
		return map[string]string{"bg-": "background-color:", "text-": "color:", "border-": "border-color:"}[prefix] + v
	}
	if class == "ring" {
		return "box-shadow:0 0 0 3px var(--bp-ring,var(--bp-accent))"
	}
	return ""
}
