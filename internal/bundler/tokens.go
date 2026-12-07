package bundler

import (
	"os"
	"strings"

	blueprint "github.com/samzong/blueprint"
)

const (
	DefaultTailwindBrowserCDNURL = "https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4"
	DefaultESMCDNBaseURL         = "https://esm.sh"
	DefaultReactVersion          = "19"
)

const tailwindThemeCSS = `@theme inline {
  --color-bp-bg: var(--bp-bg);
  --color-bp-surface: var(--bp-surface);
  --color-bp-fg: var(--bp-fg);
  --color-bp-muted: var(--bp-muted);
  --color-bp-border: var(--bp-border);
  --color-bp-accent: var(--bp-accent);
  --font-sans: var(--bp-font-sans);
  --font-mono: var(--bp-font-mono);
  --radius-bp: var(--bp-radius);
}`

var baseTokens = func() string {
	data, _ := blueprint.EmbeddedAssetsFS.ReadFile("assets/runtime/tokens.css")
	return "@layer base {\n" + strings.ReplaceAll(string(data), ":root", ":where(:root)") + `
:where(:root){--bp-bg:var(--bg,#fff);--bp-surface:var(--bg-subtle,#fafafa);--bp-fg:var(--fg,#0a0a0a);--bp-muted:var(--fg-muted,#525252);--bp-border:var(--border,#e7e7e7);--bp-accent:var(--accent,#2563eb);--bp-font-sans:var(--font-sans,system-ui,sans-serif);--bp-font-mono:var(--font-mono,ui-monospace,monospace);--bp-radius:.5rem}
:where(*,*::before,*::after){box-sizing:border-box;border-width:0;border-style:solid;border-color:var(--bp-border)}
:where(body){margin:0;font-family:var(--bp-font-sans);color:var(--bp-fg);background:var(--bp-bg);line-height:1.5}
:where(button,input,textarea,select){font:inherit;color:inherit}
:where(img,svg,video){max-width:100%;vertical-align:middle}
}
`
}()

func BaseTokensCSS() string { return baseTokens }

func TailwindThemeCSS() string { return tailwindThemeCSS }

func TailwindBrowserCDNURL() string {
	if custom := strings.TrimSpace(os.Getenv("BLUEPRINT_TAILWIND_CDN")); custom != "" {
		return custom
	}
	return DefaultTailwindBrowserCDNURL
}

func ESMCDNBaseURL() string {
	if custom := strings.TrimSpace(os.Getenv("BLUEPRINT_ESM_CDN")); custom != "" {
		return strings.TrimRight(custom, "/")
	}
	return DefaultESMCDNBaseURL
}
