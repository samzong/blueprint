package render

import (
	"encoding/json"
	"fmt"
)

func (r *pageRunner) runSlides() error {
	mode := "light"
	if r.spec.Theme != nil && r.spec.Theme.Metadata.Mode == "dark" {
		mode = "dark"
	}
	if err := r.setViewport(1920, 1080); err != nil {
		return err
	}
	if err := r.setColorScheme(mode); err != nil {
		return err
	}
	r.tracker.setScope("1920x1080", mode, "", "", "")
	if err := r.navigate(r.entry); err != nil {
		return err
	}

	readyJS := `new Promise(resolve => {
		const start = Date.now();
		const check = () => {
			if (typeof Reveal !== "undefined" && typeof Reveal.isReady === "function" && Reveal.isReady()) {
				resolve(true);
				return;
			}
			if (Date.now() - start > 5000) {
				resolve(false);
				return;
			}
			setTimeout(check, 50);
		};
		check();
	})`
	var ready bool
	if err := r.evalMain(readyJS, &ready); err != nil || !ready {
		return fmt.Errorf("slides Reveal.js did not become ready")
	}
	var configured bool
	_ = r.evalMain(`(() => { if (typeof Reveal !== "undefined" && typeof Reveal.configure === "function") { Reveal.configure({ transition: "none", backgroundTransition: "none" }); return true; } return false; })()`, &configured)

	var localeInfo struct {
		Active  string   `json:"active"`
		Locales []string `json:"locales"`
	}
	if err := r.evalMain(`(() => {
		const active = document.documentElement.lang || "default";
		const list = Array.from(document.querySelectorAll('template[data-slides-lang]')).map(t => t.dataset.slidesLang).filter(Boolean);
		const ordered = [active, ...list.filter(l => l !== active)];
		return { active, locales: ordered };
	})()`, &localeInfo); err != nil {
		return err
	}
	if len(localeInfo.Locales) == 0 {
		localeInfo.Locales = []string{"default"}
	}

	for lIdx, loc := range localeInfo.Locales {
		if lIdx > 0 {
			locJSON, _ := json.Marshal(loc)
			switchJS := fmt.Sprintf(`(() => {
				const lang = %s;
				const btn = document.querySelector('[data-slides-switch="' + CSS.escape(lang) + '"]');
				if (btn) { btn.click(); return true; }
				const tpl = Array.from(document.querySelectorAll('template[data-slides-lang]')).find(t => t.dataset.slidesLang === lang);
				if (!tpl) return false;
				document.querySelector('.reveal .slides').replaceChildren(tpl.content.cloneNode(true));
				document.documentElement.lang = lang;
				if (tpl.dataset.slidesTitle) document.title = tpl.dataset.slidesTitle;
				Reveal.sync();
				Reveal.slide(0, 0);
				return true;
			})()`, string(locJSON))
			var switched bool
			if err := r.evalMain(switchJS, &switched); err != nil || !switched {
				return fmt.Errorf("failed to switch slides locale to %q", loc)
			}
			if err := r.waitSettled(); err != nil {
				return err
			}
		}

		var coords [][2]int
		if err := r.evalMain(`(() => {
			const out = [];
			const hSlides = Array.from(document.querySelectorAll('.reveal .slides > section'));
			hSlides.forEach((sec, h) => {
				const vSlides = Array.from(sec.children).filter(c => c.localName === 'section');
				if (vSlides.length > 0) {
					vSlides.forEach((_, v) => out.push([h, v]));
				} else {
					out.push([h, 0]);
				}
			});
			return out;
		})()`, &coords); err != nil {
			return err
		}

		for _, coord := range coords {
			h, v := coord[0], coord[1]
			slideLabel := fmt.Sprintf("%d.%d", h+1, v+1)
			r.tracker.setScope("1920x1080", mode, loc, slideLabel, "")
			navSlideJS := fmt.Sprintf(`(() => { Reveal.slide(%d, %d, 999); return true; })()`, h, v)
			var ok bool
			if err := r.evalMain(navSlideJS, &ok); err != nil {
				return err
			}
			if err := r.waitSettled(); err != nil {
				return err
			}

			var stage slideStageMeasure
			if err := r.evalIsolated(slideStageProbeJS, &stage); err != nil {
				return err
			}
			if stage.Ready && (stage.OverflowX || stage.OverflowY) {
				r.tracker.addDiagnostic(Diagnostic{
					Code:      "slide-stage-overflow",
					Severity:  "error",
					Viewport:  "1920x1080",
					Mode:      mode,
					Locale:    loc,
					Slide:     slideLabel,
					Selector:  stage.Selector,
					Actual:    fmt.Sprintf("%.0fx%.0f (scroll %.0fx%.0f)", stage.MaxRight, stage.MaxBottom, stage.ScrollW, stage.ScrollH),
					Threshold: fmt.Sprintf("%.0fx%.0f", stage.StageWidth, stage.StageHeight),
					Message:   fmt.Sprintf("Slide %s (%s) overflows %.0fx%.0f stage (max content %.0fx%.0f, scroll %.0fx%.0f)", slideLabel, loc, stage.StageWidth, stage.StageHeight, stage.MaxRight, stage.MaxBottom, stage.ScrollW, stage.ScrollH),
				})
			}

			if _, err := r.runPass("1920x1080", 1920, mode, loc, slideLabel, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

const slideStageProbeJS = `(() => {
	const stage = document.querySelector('.reveal .slides');
	const present = Array.from(document.querySelectorAll('.reveal .slides section.present')).pop();
	if (!stage || !present) return { ready: false };
	const stageW = stage.offsetWidth || 1920;
	const stageH = stage.offsetHeight || 1080;
	const stageRect = stage.getBoundingClientRect();
	const presentRect = present.getBoundingClientRect();
	const scaleX = stageRect.width > 0 ? stageRect.width / stageW : 1;
	const scaleY = stageRect.height > 0 ? stageRect.height / stageH : 1;
	const scrollW = present.scrollWidth;
	const scrollH = present.scrollHeight;
	let maxRight = scrollW;
	let maxBottom = scrollH;
	let culprit = present.id ? ('#' + CSS.escape(present.id)) : 'section.present';
	for (const el of present.querySelectorAll('*')) {
		if (el.closest('aside.notes, script, style, template')) continue;
		const st = getComputedStyle(el);
		if (st.display === 'none' || st.visibility === 'hidden' || Number(st.opacity) === 0) continue;
		const b = el.getBoundingClientRect();
		if (b.width <= 0 || b.height <= 0) continue;
		const right = (b.right - presentRect.left) / scaleX;
		const bottom = (b.bottom - presentRect.top) / scaleY;
		if (right > maxRight) {
			maxRight = right;
			culprit = el.id ? ('#' + CSS.escape(el.id)) : el.localName;
		}
		if (bottom > maxBottom) {
			maxBottom = bottom;
			culprit = el.id ? ('#' + CSS.escape(el.id)) : el.localName;
		}
	}
	return {
		ready: true,
		stageWidth: stageW,
		stageHeight: stageH,
		scrollWidth: scrollW,
		scrollHeight: scrollH,
		maxRight,
		maxBottom,
		selector: culprit,
		overflowX: scrollW > stageW + 2 || maxRight > stageW + 4,
		overflowY: scrollH > stageH + 2 || maxBottom > stageH + 4,
	};
})()`
