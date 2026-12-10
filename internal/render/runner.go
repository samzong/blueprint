package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/samzong/blueprint/internal/delivery"
)

type viewportSpec struct {
	name   string
	width  int
	height int
}

var standardViewports = []viewportSpec{
	{name: "1280x900", width: 1280, height: 900},
	{name: "375x812", width: 375, height: 812},
}

func Check(ctx context.Context, spec TargetSpec) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	executable, err := DiscoverBrowser(nil)
	if err != nil {
		return Result{
			Status: "unverified",
			Unverified: []UnverifiedItem{{
				Scope:  "rendered",
				Reason: err.Error(),
			}},
		}
	}

	server, err := delivery.StartPreview(runCtx, delivery.PreviewOptions{
		RootDir:           spec.RootDir,
		AdditionalRoot:    spec.AdditionalRoot,
		EntryPath:         spec.EntryFile,
		DisableLiveReload: true,
		DisableWatcher:    true,
	})
	if err != nil {
		return Result{
			Status: "unverified",
			Unverified: []UnverifiedItem{{
				Scope:  "rendered",
				Reason: fmt.Sprintf("start isolated check server: %v", err),
			}},
		}
	}
	defer server.Close()

	parsedEntry, err := url.Parse(server.URL())
	if err != nil {
		return unverifiedResult("", fmt.Sprintf("invalid preview URL: %v", err))
	}

	browser, err := launchBrowser(runCtx, executable, parsedEntry.Host)
	if err != nil {
		return Result{
			Status: "unverified",
			Unverified: []UnverifiedItem{{
				Scope:  "rendered",
				Reason: err.Error(),
			}},
		}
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
		return unverifiedResult(browser.product, fmt.Sprintf("create browser target: %v", err))
	}
	tracker.setPrimaryTarget(targetRes.TargetID)
	var attachRes struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.client.Call(runCtx, "", "Target.attachToTarget", map[string]any{
		"targetId": targetRes.TargetID,
		"flatten":  true,
	}, &attachRes); err != nil {
		return unverifiedResult(browser.product, fmt.Sprintf("attach browser target: %v", err))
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
		return unverifiedResult(browser.product, fmt.Sprintf("enable browser Target.setAutoAttach: %v", err))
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
			return unverifiedResult(browser.product, fmt.Sprintf("enable %s: %v", initCall.method, err))
		}
	}

	r := &pageRunner{
		ctx:     runCtx,
		client:  browser.client,
		sid:     sid,
		spec:    spec,
		tracker: tracker,
		entry:   server.URL(),
		loadMu:  &loadMu,
		loadCh:  &loadCh,
		unvSeen: map[string]struct{}{},
	}

	if err := r.execute(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return unverifiedResult(browser.product, fmt.Sprintf("rendered check interrupted: %v", err))
		}
		return unverifiedResult(browser.product, err.Error())
	}

	diags, skipped := tracker.snapshot()
	result := Result{
		Status:              "passed",
		Browser:             browser.product,
		Diagnostics:         diags,
		Unverified:          r.unverified,
		SkippedExternalURLs: skipped,
	}

	if spec.Theme != nil {
		if spec.Theme.Metadata.Invariants == nil || spec.Theme.Metadata.Invariants.IsEmpty() {
			result.ThemeInvariants = "unverified"
			result.Unverified = append(result.Unverified, UnverifiedItem{
				Scope:  "theme-invariants",
				Reason: "active THEME.md does not declare frontmatter invariants; inspect prose rules visually",
			})
		} else {
			themeFailed := false
			for _, d := range diags {
				if strings.HasPrefix(d.Code, "theme-") {
					themeFailed = true
					break
				}
			}
			if themeFailed {
				result.ThemeInvariants = "failed"
			} else {
				result.ThemeInvariants = "verified"
			}
		}
	}

	if spec.ThemeUnavailable != "" {
		result.ThemeInvariants = "unverified"
		result.Unverified = append(result.Unverified, UnverifiedItem{Scope: "theme-invariants", Reason: spec.ThemeUnavailable})
	}

	for _, d := range result.Diagnostics {
		if d.Severity == "" || d.Severity == "error" {
			result.Status = "failed"
			break
		}
	}
	return result
}

func unverifiedResult(browser string, reason string) Result {
	return Result{
		Status:  "unverified",
		Browser: browser,
		Unverified: []UnverifiedItem{{
			Scope:  "rendered",
			Reason: reason,
		}},
	}
}

type pageRunner struct {
	ctx        context.Context
	client     *cdpClient
	sid        string
	spec       TargetSpec
	tracker    *sessionTracker
	entry      string
	frameID    string
	deckMode   bool
	loadMu     *sync.Mutex
	loadCh     *chan struct{}
	unverified []UnverifiedItem
	unvSeen    map[string]struct{}
}

func (r *pageRunner) addUnverified(item UnverifiedItem) {
	key := strings.Join([]string{item.Scope, item.Viewport, item.Mode, item.Selector, item.Reason}, "|")
	if _, ok := r.unvSeen[key]; ok {
		return
	}
	r.unvSeen[key] = struct{}{}
	r.unverified = append(r.unverified, item)
}

func (r *pageRunner) setViewport(w, h int) error {
	return r.client.Call(r.ctx, r.sid, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             w,
		"height":            h,
		"deviceScaleFactor": 1,
		"mobile":            false,
	}, nil)
}

func (r *pageRunner) setColorScheme(mode string) error {
	return r.client.Call(r.ctx, r.sid, "Emulation.setEmulatedMedia", map[string]any{
		"features": []map[string]string{
			{"name": "prefers-color-scheme", "value": mode},
		},
	}, nil)
}

func (r *pageRunner) navigate(targetURL string) error {
	ch := make(chan struct{})
	r.loadMu.Lock()
	*r.loadCh = ch
	r.loadMu.Unlock()

	var navRes struct {
		FrameID   string `json:"frameId"`
		ErrorText string `json:"errorText"`
	}
	if err := r.client.Call(r.ctx, r.sid, "Page.navigate", map[string]any{"url": targetURL}, &navRes); err != nil {
		return fmt.Errorf("navigate to %s: %w", targetURL, err)
	}
	if navRes.ErrorText != "" {
		return fmt.Errorf("navigate error for %s: %s", targetURL, navRes.ErrorText)
	}
	if navRes.FrameID != "" {
		r.frameID = navRes.FrameID
	}

	select {
	case <-ch:
	case <-time.After(10 * time.Second):
	case <-r.ctx.Done():
		return r.ctx.Err()
	}

	return r.waitSettled()
}

func (r *pageRunner) waitSettled() error {
	script := `new Promise(resolve => {
		const finish = () => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(resolve, 40)));
		if (document.fonts && document.fonts.ready) {
			Promise.race([document.fonts.ready, new Promise(res => setTimeout(res, 1000))]).then(finish, finish);
		} else {
			finish();
		}
	})`
	var ignored any
	_ = r.evalMain(script, &ignored)
	return r.ctx.Err()
}

func (r *pageRunner) evalMain(expression string, out any) error {
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	err := r.client.Call(r.ctx, r.sid, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	}, &res)
	if err != nil {
		return err
	}
	if res.ExceptionDetails != nil {
		return fmt.Errorf("evaluate error: %s", res.ExceptionDetails.Text)
	}
	if out != nil && len(res.Result.Value) > 0 {
		return json.Unmarshal(res.Result.Value, out)
	}
	return nil
}

func (r *pageRunner) evalIsolated(expression string, out any) error {
	if r.frameID == "" {
		var tree struct {
			FrameTree struct {
				Frame struct {
					ID string `json:"id"`
				} `json:"frame"`
			} `json:"frameTree"`
		}
		if err := r.client.Call(r.ctx, r.sid, "Page.getFrameTree", nil, &tree); err != nil {
			return err
		}
		r.frameID = tree.FrameTree.Frame.ID
	}
	var world struct {
		ExecutionContextID int `json:"executionContextId"`
	}
	if err := r.client.Call(r.ctx, r.sid, "Page.createIsolatedWorld", map[string]any{
		"frameId":             r.frameID,
		"worldName":           "blueprint-probe",
		"grantUniveralAccess": false,
	}, &world); err != nil {
		return fmt.Errorf("create isolated world: %w", err)
	}

	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := r.client.Call(r.ctx, r.sid, "Runtime.evaluate", map[string]any{
		"contextId":     world.ExecutionContextID,
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	}, &res); err != nil {
		return err
	}
	if res.ExceptionDetails != nil {
		detail := res.ExceptionDetails.Text
		if res.ExceptionDetails.Exception != nil && res.ExceptionDetails.Exception.Description != "" {
			detail = res.ExceptionDetails.Exception.Description
		}
		return fmt.Errorf("isolated probe error: %s", detail)
	}
	if out != nil && len(res.Result.Value) > 0 {
		return json.Unmarshal(res.Result.Value, out)
	}
	return nil
}

func (r *pageRunner) execute() error {
	initialMode := "light"
	if r.spec.Theme != nil && r.spec.Theme.Metadata.Mode == "dark" {
		initialMode = "dark"
	}
	if err := r.setViewport(1280, 900); err != nil {
		return err
	}
	if err := r.setColorScheme(initialMode); err != nil {
		return err
	}
	r.tracker.setScope("1280x900", initialMode, "", "", "")
	if err := r.navigate(r.entry); err != nil {
		return err
	}

	if r.spec.Format != "svg" {
		var hasRevealSlides bool
		_ = r.evalMain(`Boolean(document.querySelector('.reveal .slides'))`, &hasRevealSlides)
		if hasRevealSlides {
			r.deckMode = true
			return r.runSlides()
		}
	}

	firstDom, err := r.runPass("1280x900", 1280, initialMode, "", "", "")
	if err != nil {
		return err
	}

	modes := []string{initialMode}
	if r.shouldTestDark(initialMode, firstDom.SupportsDarkMedia) {
		modes = append(modes, "dark")
	}

	for modeIdx, mode := range modes {
		for vpIdx, vp := range standardViewports {
			if modeIdx == 0 && vpIdx == 0 {
				continue
			}
			if err := r.setViewport(vp.width, vp.height); err != nil {
				return err
			}
			if err := r.setColorScheme(mode); err != nil {
				return err
			}
			if err := r.waitSettled(); err != nil {
				return err
			}
			r.tracker.setScope(vp.name, mode, "", "", "")
			if _, err := r.runPass(vp.name, vp.width, mode, "", "", ""); err != nil {
				return err
			}
		}
	}

	if r.spec.Format == "markdown" {
		if err := r.runDocsTraversal(initialMode); err != nil {
			return err
		}
	}
	return nil
}

func (r *pageRunner) shouldTestDark(initialMode string, supportsDarkMedia bool) bool {
	if initialMode == "dark" {
		return false
	}
	if r.spec.Theme != nil {
		if r.spec.Theme.Metadata.Mode == "both" {
			return true
		}
		if r.spec.Theme.Metadata.Mode == "light" {
			return false
		}
		if _, hasDark := r.spec.Theme.Metadata.Palettes["dark"]; hasDark {
			return true
		}
	}
	return supportsDarkMedia
}

func (r *pageRunner) runDocsTraversal(mode string) error {
	if err := r.setViewport(1280, 900); err != nil {
		return err
	}
	if err := r.setColorScheme(mode); err != nil {
		return err
	}
	var docPaths []string
	_ = r.evalMain(`(typeof ARCHIVE !== "undefined" && Array.isArray(ARCHIVE.documents)) ? ARCHIVE.documents.map(d => d.path) : []`, &docPaths)
	limit := len(docPaths)
	if limit > 50 {
		limit = 50
	}
	for i := 1; i < limit; i++ {
		docPath := docPaths[i]
		r.tracker.setScope("1280x900", mode, "", "", docPath)
		pathJSON, _ := json.Marshal(docPath)
		switchJS := fmt.Sprintf(`(() => {
			const target = %s;
			const btn = Array.from(document.querySelectorAll('#docs .doc-button')).find(b => b.title === target);
			if (btn) { btn.click(); return true; }
			return false;
		})()`, string(pathJSON))
		var clicked bool
		if err := r.evalMain(switchJS, &clicked); err != nil || !clicked {
			continue
		}
		if err := r.waitSettled(); err != nil {
			return err
		}
		if _, err := r.runPass("1280x900", 1280, mode, "", "", docPath); err != nil {
			return err
		}
	}
	return nil
}
