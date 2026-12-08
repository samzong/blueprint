package slides

import blueprint "github.com/samzong/blueprint"

const baseCSS = `:where(:root){--bp-bg:#fff;--bp-surface:#f5f5f5;--bp-fg:#0a0a0a;--bp-muted:#525252;--bp-border:#d4d4d4;--bp-accent:#2563eb;--bp-font-sans:system-ui,sans-serif;--bp-font-mono:ui-monospace,monospace;--bg:var(--bp-bg);--bg-muted:var(--bp-surface);--bg-subtle:var(--bp-surface);--fg:var(--bp-fg);--fg-muted:var(--bp-muted);--fg-subtle:var(--bp-muted);--border:var(--bp-border);--border-strong:var(--bp-border);--accent:var(--bp-accent);--font-sans:var(--bp-font-sans);--font-mono:var(--bp-font-mono)}
:where(body){margin:0;background:var(--bp-bg);color:var(--bp-fg);font-family:var(--bp-font-sans)}
:where(.bp-brand){display:flex;align-items:center;gap:1rem;padding:1rem 2rem}
:where(.bp-brand img){max-height:2rem;max-width:12rem}
:where(.bp-footer){display:flex;justify-content:space-between;padding:1rem 2rem;color:var(--bp-muted)}
:where(.reveal){color:var(--bp-fg);font-family:var(--bp-font-sans)}
:where(.reveal .slides section){box-sizing:border-box;text-align:start}
:where(.bp-languages){position:fixed;bottom:1rem;left:1rem;z-index:50;display:flex;gap:.5rem}
`

func readAsset(name string) string {
	data, err := blueprint.EmbeddedAssetsFS.ReadFile("assets/" + name)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func runtimeCSS() string {
	return "@layer blueprint-runtime, theme;\n@layer blueprint-runtime{" + readAsset("vendor/reveal/reset.css") + readAsset("vendor/reveal/reveal.css") + "\n" + baseCSS + "}"
}

const revealScript = `const deck=Reveal.initialize({width:1920,height:1080,hash:true,plugins:[RevealNotes],controls:true,progress:true,center:false,keyboard:{70:null}});
document.addEventListener('keydown',e=>{if(e.defaultPrevented||e.altKey||e.ctrlKey||e.metaKey||e.target.closest('input,textarea,select,[contenteditable]'))return;if(e.key.toLowerCase()==='f'){e.preventDefault();if(document.fullscreenElement){document.exitFullscreen().catch(()=>{});}else{document.documentElement.requestFullscreen?.().catch(()=>{});}}});
document.querySelectorAll('[data-slides-switch]').forEach(button=>button.addEventListener('click',()=>{const lang=button.dataset.slidesSwitch;const template=Array.from(document.querySelectorAll('template[data-slides-lang]')).find(t=>t.dataset.slidesLang===lang);if(!template)return;const index=Reveal.getIndices();document.querySelector('.reveal .slides').replaceChildren(template.content.cloneNode(true));document.documentElement.lang=lang;document.title=template.dataset.slidesTitle||document.title;document.querySelectorAll('[data-slides-switch]').forEach(b=>b.setAttribute('aria-pressed',String(b===button)));Reveal.sync();Reveal.slide(index.h,index.v);}));`
