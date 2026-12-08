package themes

import "fmt"

func LegacyTokenCSS(id string) (string, bool) {
	var background, foreground, accent, font string
	switch id {
	case "dify-x":
		background, foreground, accent, font = "#f7f8fb", "#10131a", "#0033ff", "Inter, system-ui, sans-serif"
	case "paper-mint":
		background, foreground, accent, font = "#f7f8f5", "#141c18", "#238b59", "Inter, system-ui, sans-serif"
	case "briefing":
		background, foreground, accent, font = "#ffffff", "#0a0a0f", "#0033ff", "Inter, system-ui, sans-serif"
	case "win98-web":
		background, foreground, accent, font = "#c0c0c0", "#000000", "#000080", "Tahoma, system-ui, sans-serif"
	default:
		return "", false
	}
	return fmt.Sprintf("@layer theme {\n:where(:root) {\n  --bp-bg: %s;\n  --bp-fg: %s;\n  --bp-accent: %s;\n  --bp-font-sans: %s;\n}\n}\n", background, foreground, accent, font), true
}
