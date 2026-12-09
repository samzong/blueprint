package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samzong/blueprint"
)

const liveReloadScript = `<script>(function(){try{var k="__bp_scroll",raw=sessionStorage.getItem(k);if(raw){sessionStorage.removeItem(k);var s=JSON.parse(raw);if(s&&s.path===location.pathname){window.addEventListener("load",function(){window.scrollTo(s.x||0,s.y||0);});}}}catch(e){}try{var es=new EventSource("/__blueprint/events");es.addEventListener("reload",function(){try{sessionStorage.setItem("__bp_scroll",JSON.stringify({path:location.pathname,x:window.scrollX,y:window.scrollY}));}catch(e){}location.reload();});}catch(e){}})();</script>`

type PreviewOptions struct {
	RootDir           string
	AdditionalRoot    string
	EntryPath         string
	TargetLabel       string
	Port              int
	OpenBrowser       bool
	DisableLiveReload bool
	DisableWatcher    bool
	WatchPaths        []string
	Rebuild           func(ctx context.Context) (newRootDir string, err error)
	OnError           func(error)
}

type rootState struct {
	canonical string
	root      *os.Root
}

type sseHub struct {
	mu      sync.Mutex
	clients map[chan string]struct{}
	closed  bool
}

func newSSEHub() *sseHub {
	return &sseHub{
		clients: make(map[chan string]struct{}),
	}
}

func (h *sseHub) subscribe() (chan string, func()) {
	ch := make(chan string, 8)
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	h.clients[ch] = struct{}{}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		if _, ok := h.clients[ch]; ok {
			delete(h.clients, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

func (h *sseHub) broadcastReload() {
	payload := fmt.Sprintf("event: reload\ndata: {\"ts\":%d}\n\n", time.Now().UnixMilli())
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	for ch := range h.clients {
		select {
		case ch <- payload:
		default:
		}
	}
}

func (h *sseHub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for ch := range h.clients {
		delete(h.clients, ch)
		close(ch)
	}
}

type PreviewServer struct {
	opts           PreviewOptions
	listener       net.Listener
	server         *http.Server
	hub            *sseHub
	annotateScript []byte
	port           int
	addr           string
	entryRel       string
	rootMu         sync.RWMutex
	primary        *rootState
	additional     *rootState
	watcherCancel  context.CancelFunc
	watcherDone    chan struct{}
	serveDone      chan struct{}
	serveErr       error
	closeOnce      sync.Once
	closeErr       error
	ctx            context.Context
	cancel         context.CancelFunc
}

func AvailablePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("allocate preview port: %w", err)
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("unexpected listener address type")
	}
	return addr.Port, nil
}

func openRootState(dir string) (*rootState, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	canonical, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s: preview root is not a directory", dir)
	}
	r, err := os.OpenRoot(canonical)
	if err != nil {
		return nil, err
	}
	return &rootState{canonical: canonical, root: r}, nil
}

func StartPreview(ctx context.Context, opts PreviewOptions) (*PreviewServer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rootDir := opts.RootDir
	if rootDir == "" && opts.EntryPath != "" {
		rootDir = filepath.Dir(opts.EntryPath)
	}
	if rootDir == "" {
		return nil, errors.New("preview root directory is required")
	}

	primary, err := openRootState(rootDir)
	if err != nil {
		return nil, fmt.Errorf("open preview root: %w", err)
	}

	var additional *rootState
	if opts.AdditionalRoot != "" {
		additional, err = openRootState(opts.AdditionalRoot)
		if err != nil {
			primary.root.Close()
			return nil, fmt.Errorf("open additional preview root: %w", err)
		}
	}

	entryRel := ""
	if opts.EntryPath != "" {
		entryRel, err = resolveEntryRel(opts.EntryPath, primary.canonical, additional)
		if err != nil {
			primary.root.Close()
			if additional != nil {
				additional.root.Close()
			}
			return nil, err
		}
	}

	bindAddr := fmt.Sprintf("127.0.0.1:%d", opts.Port)
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		primary.root.Close()
		if additional != nil {
			additional.root.Close()
		}
		return nil, fmt.Errorf("listen %s: %w", bindAddr, err)
	}

	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		ln.Close()
		primary.root.Close()
		if additional != nil {
			additional.root.Close()
		}
		return nil, errors.New("unexpected listener address")
	}

	var annotateScript []byte
	if !opts.DisableLiveReload {
		annotateScript, err = loadAnnotateScript()
		if err != nil {
			ln.Close()
			primary.root.Close()
			if additional != nil {
				additional.root.Close()
			}
			return nil, fmt.Errorf("load preview annotator script: %w", err)
		}
	}

	srvCtx, srvCancel := context.WithCancel(ctx)
	ps := &PreviewServer{
		opts:           opts,
		listener:       ln,
		hub:            newSSEHub(),
		annotateScript: annotateScript,
		port:           tcpAddr.Port,
		addr:           ln.Addr().String(),
		entryRel:       entryRel,
		primary:        primary,
		additional:     additional,
		serveDone:      make(chan struct{}),
		ctx:            srvCtx,
		cancel:         srvCancel,
	}

	ps.server = &http.Server{
		Handler:           http.HandlerFunc(ps.handleHTTP),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		defer close(ps.serveDone)
		err := ps.server.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			ps.serveErr = err
		}
	}()

	ps.watcherDone = make(chan struct{})
	if opts.DisableWatcher {
		close(ps.watcherDone)
	} else {
		watchPaths := opts.WatchPaths
		if len(watchPaths) == 0 {
			watchPaths = []string{primary.canonical}
		}
		wCtx, wCancel := context.WithCancel(srvCtx)
		ps.watcherCancel = wCancel
		if err := ps.startWatcher(wCtx, watchPaths); err != nil {
			close(ps.watcherDone)
			_ = ps.Close()
			return nil, fmt.Errorf("start preview watcher: %w", err)
		}
	}

	go func() {
		<-srvCtx.Done()
		_ = ps.Close()
	}()

	if opts.OpenBrowser {
		go openSystemBrowser(ps.URL(), opts.OnError)
	}

	return ps, nil
}

func resolveEntryRel(entryPath, primaryCanonical string, additional *rootState) (string, error) {
	candidate := entryPath
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(primaryCanonical, candidate)
	}
	absEntry, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	if evalEntry, err := filepath.EvalSymlinks(absEntry); err == nil {
		absEntry = evalEntry
	} else if evalDir, dirErr := filepath.EvalSymlinks(filepath.Dir(absEntry)); dirErr == nil {
		absEntry = filepath.Join(evalDir, filepath.Base(absEntry))
	}

	if rel, ok := relWithinRoot(primaryCanonical, absEntry); ok {
		return rel, nil
	}
	if additional != nil {
		if rel, ok := relWithinRoot(additional.canonical, absEntry); ok {
			return rel, nil
		}
	}
	return "", fmt.Errorf("entry must be inside preview root: %s", primaryCanonical)
}

func relWithinRoot(root, target string) (string, bool) {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return "", false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	if rel == "." {
		return "", true
	}
	return filepath.ToSlash(rel), true
}

func (s *PreviewServer) URL() string {
	if s.entryRel == "" {
		return fmt.Sprintf("http://127.0.0.1:%d/", s.port)
	}
	parts := strings.Split(s.entryRel, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return fmt.Sprintf("http://127.0.0.1:%d/%s", s.port, strings.Join(parts, "/"))
}

func (s *PreviewServer) Addr() string {
	return s.addr
}

func (s *PreviewServer) Port() int {
	return s.port
}

func (s *PreviewServer) TriggerReload() {
	s.hub.broadcastReload()
}

func (s *PreviewServer) SwapRoot(newRootDir string) error {
	next, err := openRootState(newRootDir)
	if err != nil {
		return err
	}
	s.rootMu.Lock()
	old := s.primary
	s.primary = next
	s.rootMu.Unlock()
	if old != nil && old.root != nil {
		_ = old.root.Close()
	}
	return nil
}

func (s *PreviewServer) Wait() error {
	<-s.serveDone
	if s.watcherDone != nil {
		<-s.watcherDone
	}
	return s.serveErr
}

func (s *PreviewServer) Close() error {
	s.closeOnce.Do(func() {
		s.cancel()
		if s.watcherCancel != nil {
			s.watcherCancel()
		}
		s.hub.closeAll()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		err := s.server.Shutdown(shutdownCtx)
		if errors.Is(err, context.DeadlineExceeded) {
			err = s.server.Close()
		}
		<-s.serveDone
		if s.watcherDone != nil {
			<-s.watcherDone
		}
		s.rootMu.Lock()
		if s.primary != nil && s.primary.root != nil {
			_ = s.primary.root.Close()
		}
		if s.additional != nil && s.additional.root != nil {
			_ = s.additional.root.Close()
		}
		s.rootMu.Unlock()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.closeErr = err
		}
	})
	return s.closeErr
}

func isAllowedPreviewHost(hostHeader string) bool {
	if hostHeader == "" {
		return true
	}
	host := hostHeader
	if strings.HasPrefix(host, "[") {
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		} else {
			host = strings.Trim(host, "[]")
		}
	} else if strings.Count(host, ":") == 1 {
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
	}
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func (s *PreviewServer) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if !isAllowedPreviewHost(r.Host) {
		http.Error(w, "Misdirected Request", http.StatusMisdirectedRequest)
		return
	}

	if r.URL.Path == "/__blueprint/events" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		s.handleSSE(w, r)
		return
	}

	if r.URL.Path == "/__blueprint/annotate.js" && !s.opts.DisableLiveReload {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		s.handleAnnotateScript(w, r)
		return
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	rel, status := validatePreviewPath(r.URL.Path)
	if status != 0 {
		w.WriteHeader(status)
		return
	}

	s.rootMu.RLock()
	primary := s.primary
	additional := s.additional
	s.rootMu.RUnlock()

	code, served := s.serveFromRoot(w, r, primary, rel)
	if served {
		return
	}
	if code == http.StatusNotFound && additional != nil {
		code, served = s.serveFromRoot(w, r, additional, rel)
		if served {
			return
		}
	}
	w.WriteHeader(code)
}

func (s *PreviewServer) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_, _ = io.WriteString(w, ": connected\n\n")
	flusher.Flush()

	ch, unsub := s.hub.subscribe()
	defer unsub()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			if _, err := io.WriteString(w, msg); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := io.WriteString(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func hasBlockedPreviewSegment(slashPath string) bool {
	if slashPath == "" || slashPath == "." {
		return false
	}
	for _, seg := range strings.Split(strings.TrimPrefix(slashPath, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		if strings.HasPrefix(seg, ".") || strings.EqualFold(seg, "node_modules") {
			return true
		}
	}
	return false
}

func validatePreviewPath(rawPath string) (string, int) {
	if strings.ContainsRune(rawPath, 0) || strings.ContainsRune(rawPath, '\\') {
		return "", http.StatusBadRequest
	}
	trimmed := strings.TrimPrefix(rawPath, "/")
	if trimmed != "" {
		for _, seg := range strings.Split(trimmed, "/") {
			if seg == ".." {
				return "", http.StatusForbidden
			}
			if seg == "" || seg == "." {
				continue
			}
			if strings.HasPrefix(seg, ".") || strings.EqualFold(seg, "node_modules") {
				return "", http.StatusNotFound
			}
		}
	}
	cleaned := path.Clean("/" + rawPath)
	rel := strings.TrimPrefix(cleaned, "/")
	if rel == "" {
		return ".", 0
	}
	return rel, 0
}

func (s *PreviewServer) serveFromRoot(w http.ResponseWriter, r *http.Request, rs *rootState, rel string) (int, bool) {
	if rs == nil || rs.root == nil {
		return http.StatusNotFound, false
	}
	if code := checkRootPathSafety(rs, rel); code != 0 {
		return code, false
	}

	info, err := rs.root.Stat(rel)
	if err != nil {
		return mapRootErrToStatus(err), false
	}
	if info.IsDir() {
		if rel == "." {
			rel = "index.html"
		} else {
			rel = path.Join(rel, "index.html")
		}
		if code := checkRootPathSafety(rs, rel); code != 0 {
			return code, false
		}
		info, err = rs.root.Stat(rel)
		if err != nil {
			return mapRootErrToStatus(err), false
		}
	}
	if !info.Mode().IsRegular() {
		return http.StatusNotFound, false
	}

	f, err := rs.root.Open(rel)
	if err != nil {
		return mapRootErrToStatus(err), false
	}
	defer f.Close()

	ct := contentTypeForPath(rel)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if strings.HasPrefix(ct, "text/html") && !s.opts.DisableLiveReload {
		q := r.URL.Query()
		if q.Has("print-pdf") {
			w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = io.Copy(w, f)
			}
			return http.StatusOK, true
		}
		raw, err := io.ReadAll(f)
		if err != nil {
			return http.StatusInternalServerError, false
		}
		injected := injectPreviewScripts(raw, s.opts.TargetLabel, !q.Has("receiver"))
		w.Header().Set("Content-Length", strconv.Itoa(len(injected)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(injected)
		}
		return http.StatusOK, true
	}

	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, f)
	}
	return http.StatusOK, true
}

func checkRootPathSafety(rs *rootState, rel string) int {
	if rel == "." || rel == "" {
		return 0
	}
	parts := strings.Split(rel, "/")
	current := ""
	for _, seg := range parts {
		if seg == ".." {
			return http.StatusForbidden
		}
		if strings.HasPrefix(seg, ".") || strings.EqualFold(seg, "node_modules") {
			return http.StatusNotFound
		}
		if current == "" {
			current = seg
		} else {
			current = path.Join(current, seg)
		}
		info, err := rs.root.Lstat(current)
		if err != nil {
			return mapRootErrToStatus(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, evalErr := filepath.EvalSymlinks(filepath.Join(rs.canonical, filepath.FromSlash(current)))
			if evalErr != nil {
				return http.StatusForbidden
			}
			resolvedRel, inside := relWithinRoot(rs.canonical, resolved)
			if !inside {
				return http.StatusForbidden
			}
			if hasBlockedPreviewSegment(resolvedRel) {
				return http.StatusNotFound
			}
		}
	}
	return 0
}

func mapRootErrToStatus(err error) int {
	if errors.Is(err, os.ErrNotExist) {
		return http.StatusNotFound
	}
	if errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrInvalid) {
		return http.StatusForbidden
	}
	msg := err.Error()
	if strings.Contains(msg, "escapes from parent") || strings.Contains(msg, "path escapes") {
		return http.StatusForbidden
	}
	return http.StatusNotFound
}

func loadAnnotateScript() ([]byte, error) {
	cssBytes, err := blueprint.EmbeddedAssetsFS.ReadFile("assets/runtime/preview-annotate.css")
	if err != nil {
		return nil, err
	}
	inspectBytes, err := blueprint.EmbeddedAssetsFS.ReadFile("assets/runtime/preview-annotate-inspect.js")
	if err != nil {
		return nil, err
	}
	uiBytes, err := blueprint.EmbeddedAssetsFS.ReadFile("assets/runtime/preview-annotate.js")
	if err != nil {
		return nil, err
	}
	cssJSON, err := json.Marshal(string(cssBytes))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString("(() => {\nconst __bpAnnotateCSS = ")
	buf.Write(cssJSON)
	buf.WriteString(";\n")
	buf.Write(inspectBytes)
	buf.WriteByte('\n')
	buf.Write(uiBytes)
	buf.WriteString("\nmountPreviewAnnotator(__bpAnnotateCSS, createAnnotateInspector);\n})();\n")
	return buf.Bytes(), nil
}

func (s *PreviewServer) handleAnnotateScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(s.annotateScript)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(s.annotateScript)
	}
}

func annotateScriptTag(targetLabel string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(targetLabel, "\r", " "), "\n", " "))
	if clean == "" {
		return `<script src="/__blueprint/annotate.js" defer></script>`
	}
	return `<script src="/__blueprint/annotate.js" data-bp-target="` + html.EscapeString(clean) + `" defer></script>`
}

func injectPreviewScripts(doc []byte, targetLabel string, includeAnnotator bool) []byte {
	snippet := liveReloadScript
	if includeAnnotator {
		snippet += annotateScriptTag(targetLabel)
	}
	lower := bytes.ToLower(doc)
	idx := bytes.LastIndex(lower, []byte("</body>"))
	if idx == -1 {
		out := make([]byte, 0, len(doc)+len(snippet))
		out = append(out, doc...)
		out = append(out, snippet...)
		return out
	}
	out := make([]byte, 0, len(doc)+len(snippet))
	out = append(out, doc[:idx]...)
	out = append(out, snippet...)
	out = append(out, doc[idx:]...)
	return out
}

func openSystemBrowser(targetURL string, onError func(error)) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", targetURL)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", targetURL)
	default:
		cmd = exec.Command("xdg-open", targetURL)
	}
	if err := cmd.Run(); err != nil && onError != nil {
		onError(fmt.Errorf("open browser for %s: %w", targetURL, err))
	}
}
