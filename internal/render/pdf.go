package render

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/samzong/blueprint/internal/delivery"
)

type PDFOptions struct {
	Format         string
	RootDir        string
	AdditionalRoot string
	EntryFile      string
	Lang           string
	Timeout        time.Duration
}

func ExportPDF(ctx context.Context, opts PDFOptions) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	executable, err := DiscoverBrowser(nil)
	if err != nil {
		return nil, err
	}

	server, err := delivery.StartPreview(runCtx, delivery.PreviewOptions{
		RootDir:           opts.RootDir,
		AdditionalRoot:    opts.AdditionalRoot,
		EntryPath:         opts.EntryFile,
		DisableLiveReload: true,
		DisableWatcher:    true,
	})
	if err != nil {
		return nil, fmt.Errorf("start isolated PDF server: %w", err)
	}
	defer server.Close()

	parsedEntry, err := url.Parse(server.URL())
	if err != nil {
		return nil, fmt.Errorf("invalid preview URL: %w", err)
	}
	q := parsedEntry.Query()
	q.Set("print-pdf", "")
	wantLang := strings.TrimSpace(opts.Lang)
	if wantLang != "" {
		q.Set("lang", wantLang)
	}
	parsedEntry.RawQuery = q.Encode()

	browser, err := launchBrowser(runCtx, executable, parsedEntry.Host)
	if err != nil {
		return nil, err
	}
	defer browser.Close()

	tracker := newSessionTracker(parsedEntry.Host)

	var loadMu sync.Mutex
	var loadCh chan struct{}
	var sidMu sync.Mutex
	var primarySID string
	browser.client.OnEvent(func(ev cdpEvent) {
		if ev.Method == "Page.loadEventFired" {
			sidMu.Lock()
			match := primarySID != "" && ev.SessionID == primarySID
			sidMu.Unlock()
			if match {
				loadMu.Lock()
				if loadCh != nil {
					close(loadCh)
					loadCh = nil
				}
				loadMu.Unlock()
			}
		}
		tracker.handleEvent(runCtx, browser.client, ev)
	})

	var targetRes struct {
		TargetID string `json:"targetId"`
	}
	if err := browser.client.Call(runCtx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &targetRes); err != nil {
		return nil, fmt.Errorf("create browser target: %w", err)
	}
	tracker.setPrimaryTarget(targetRes.TargetID)

	var attachRes struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.client.Call(runCtx, "", "Target.attachToTarget", map[string]any{
		"targetId": targetRes.TargetID,
		"flatten":  true,
	}, &attachRes); err != nil {
		return nil, fmt.Errorf("attach browser target: %w", err)
	}
	sid := attachRes.SessionID
	sidMu.Lock()
	primarySID = sid
	sidMu.Unlock()

	if err := browser.client.Call(runCtx, "", "Target.setAutoAttach", map[string]any{
		"autoAttach":             true,
		"waitForDebuggerOnStart": true,
		"flatten":                true,
	}, nil); err != nil {
		return nil, fmt.Errorf("enable browser Target.setAutoAttach: %w", err)
	}

	for _, initCall := range []struct {
		method string
		params any
	}{
		{"Page.enable", nil},
		{"Runtime.enable", nil},
		{"Network.enable", nil},
		{"DOM.enable", nil},
		{"Fetch.enable", map[string]any{"patterns": []map[string]any{{"urlPattern": "*"}}}},
		{"Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true}},
	} {
		if err := browser.client.Call(runCtx, sid, initCall.method, initCall.params, nil); err != nil {
			return nil, fmt.Errorf("enable %s: %w", initCall.method, err)
		}
	}

	r := &pageRunner{
		ctx:     runCtx,
		client:  browser.client,
		sid:     sid,
		tracker: tracker,
		entry:   parsedEntry.String(),
		loadMu:  &loadMu,
		loadCh:  &loadCh,
		unvSeen: map[string]struct{}{},
	}

	if err := r.setViewport(1440, 900); err != nil {
		return nil, err
	}
	r.tracker.setScope("1440x900", "print", wantLang, "", "")
	if err := r.navigate(parsedEntry.String()); err != nil {
		return nil, err
	}

	if err := r.prepareForPDF(wantLang); err != nil {
		return nil, err
	}

	diags, _ := tracker.snapshot()
	for _, d := range diags {
		if d.Code == "blocked-unsafe-request" {
			return nil, fmt.Errorf("blocked unsafe request during PDF export: %s", d.Message)
		}
	}

	var pdfRes struct {
		Data string `json:"data"`
	}
	if err := browser.client.Call(runCtx, sid, "Page.printToPDF", map[string]any{
		"printBackground":   true,
		"preferCSSPageSize": true,
		"landscape":         false,
		"paperWidth":        15.0,
		"paperHeight":       9.375,
		"marginTop":         0.0,
		"marginBottom":      0.0,
		"marginLeft":        0.0,
		"marginRight":       0.0,
	}, &pdfRes); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("PDF export interrupted: %w", err)
		}
		return nil, fmt.Errorf("Page.printToPDF: %w", err)
	}

	postDiags, _ := tracker.snapshot()
	for _, d := range postDiags {
		if d.Code == "blocked-unsafe-request" {
			return nil, fmt.Errorf("blocked unsafe request during PDF export: %s", d.Message)
		}
	}

	raw, err := base64.StdEncoding.DecodeString(pdfRes.Data)
	if err != nil {
		return nil, fmt.Errorf("decode PDF payload: %w", err)
	}
	if len(raw) < 8 || !bytes.HasPrefix(raw, []byte("%PDF-")) {
		return nil, errors.New("browser returned invalid PDF output")
	}
	return raw, nil
}

func (r *pageRunner) prepareForPDF(wantLang string) error {
	langJSON, _ := json.Marshal(wantLang)
	script := fmt.Sprintf(`(async () => {
		const want = %s;
		const norm = (v) => String(v || "").trim().toLowerCase();
		const primary = (v) => norm(v).split("-")[0];
		const langMatches = (actual, target) => {
			const a = norm(actual);
			const t = norm(target);
			if (!t) return true;
			return a === t || a.startsWith(t + "-") || t.startsWith(a + "-") || primary(a) === primary(t);
		};

		if (document.querySelector(".reveal .slides")) {
			await new Promise((resolve) => {
				const start = Date.now();
				const tick = () => {
					if (typeof Reveal !== "undefined" && typeof Reveal.isReady === "function" && Reveal.isReady()) {
						resolve();
						return;
					}
					if (Date.now() - start > 5000) {
						resolve();
						return;
					}
					setTimeout(tick, 50);
				};
				tick();
			});
			if (want && !langMatches(document.documentElement.lang, want)) {
				const templates = Array.from(document.querySelectorAll("template[data-slides-lang]"));
				const tpl = templates.find((t) => langMatches(t.dataset.slidesLang, want));
				if (tpl) {
					const targetLang = tpl.dataset.slidesLang;
					const btn = document.querySelector('[data-slides-switch="' + CSS.escape(targetLang) + '"]');
					if (btn) {
						btn.click();
					} else {
						document.querySelector(".reveal .slides").replaceChildren(tpl.content.cloneNode(true));
						document.documentElement.lang = targetLang;
						if (tpl.dataset.slidesTitle) document.title = tpl.dataset.slidesTitle;
						if (typeof Reveal !== "undefined") {
							if (typeof Reveal.sync === "function") Reveal.sync();
							if (typeof Reveal.layout === "function") Reveal.layout();
						}
					}
				}
			}
		} else if (want && !langMatches(document.documentElement.lang, want)) {
			const toggleCode = norm(document.documentElement.dataset.deckLangCode);
			if (toggleCode && langMatches(toggleCode, want)) {
				document.dispatchEvent(new CustomEvent("blueprint:lang-toggle", { bubbles: true }));
			}
		}

		if (document.fonts && document.fonts.ready) {
			await Promise.race([document.fonts.ready, new Promise((res) => setTimeout(res, 1500))]);
		}

		const waitImages = Array.from(document.images).map((img) => {
			if (img.complete) return Promise.resolve();
			return new Promise((resolve) => {
				const done = () => resolve();
				img.addEventListener("load", done, { once: true });
				img.addEventListener("error", done, { once: true });
			});
		});
		await Promise.race([Promise.all(waitImages), new Promise((res) => setTimeout(res, 3000))]);

		await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(resolve, 60))));
		return true;
	})()`, string(langJSON))

	var ready bool
	if err := r.evalMain(script, &ready); err != nil {
		return fmt.Errorf("prepare page for PDF: %w", err)
	}
	return r.ctx.Err()
}
