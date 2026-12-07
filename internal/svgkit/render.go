package svgkit

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

//go:embed wasm/resvg.wasm.gz
var resvgWasmGZ []byte

type RenderOptions struct {
	Width      int
	Height     int
	Scale      float64
	Background string
}

type wasmEngine struct {
	cacheDir string
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	cache    wazero.CompilationCache
	mu       sync.Mutex
	baseInst *rendererInstance
	cjkInst  *rendererInstance
}

type rendererInstance struct {
	mod       api.Module
	stderr    *bytes.Buffer
	ptr       int32
	cjkLoaded bool
}

var (
	wasmBytesOnce sync.Once
	wasmBytesData []byte
	wasmBytesErr  error

	engineMu     sync.Mutex
	activeEngine *wasmEngine
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

func ResolveCacheDir() string {
	if v := strings.TrimSpace(os.Getenv("BLUEPRINT_CACHE_DIR")); v != "" {
		return filepath.Join(v, "wazero")
	}
	if v := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); v != "" {
		return filepath.Join(v, "blueprint", "wazero")
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "blueprint", "wazero")
	}
	return filepath.Join(os.TempDir(), "blueprint", "wazero")
}

func RenderPNG(ctx context.Context, svgBytes []byte, opts RenderOptions) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	meta, err := ValidateSVG(svgBytes)
	if err != nil {
		return nil, err
	}

	targetW, targetH, err := computeTargetSize(meta, opts)
	if err != nil {
		return nil, err
	}

	var bgColor color.NRGBA
	hasBg := false
	if strings.TrimSpace(opts.Background) != "" {
		bgColor, err = parseColor(opts.Background)
		if err != nil {
			return nil, err
		}
		hasBg = bgColor.A > 0
	}

	needsCJK := containsCJK(svgBytes)
	if err := checkCJKFontAvailability(svgBytes, DiscoverFonts()); err != nil {
		return nil, err
	}
	eng, err := getEngine(ctx)
	if err != nil {
		return nil, err
	}

	renderInput := ensureSVGNamespace(svgBytes)
	pngBytes, err := eng.render(ctx, renderInput, targetW, targetH, needsCJK)
	if err != nil {
		return nil, err
	}

	if hasBg {
		pngBytes, err = compositeBackground(pngBytes, bgColor)
		if err != nil {
			return nil, err
		}
	}

	if err := verifyPNGOutput(pngBytes, targetW, targetH); err != nil {
		return nil, err
	}
	return pngBytes, nil
}

func computeTargetSize(meta *SVGMetadata, opts RenderOptions) (int, int, error) {
	if opts.Width < 0 || opts.Height < 0 || opts.Scale < 0 || math.IsNaN(opts.Scale) || math.IsInf(opts.Scale, 0) {
		return 0, 0, errors.New("render width, height, and scale must be non-negative")
	}

	var w, h float64
	switch {
	case opts.Width > 0 && opts.Height > 0:
		w = float64(opts.Width)
		h = float64(opts.Height)
	case opts.Width > 0:
		w = float64(opts.Width)
		h = float64(opts.Width) * meta.Height / meta.Width
	case opts.Height > 0:
		h = float64(opts.Height)
		w = float64(opts.Height) * meta.Width / meta.Height
	default:
		w = meta.Width
		h = meta.Height
	}

	if opts.Scale > 0 {
		w *= opts.Scale
		h *= opts.Scale
	}

	iw := int(math.Round(w))
	ih := int(math.Round(h))
	if iw < 1 {
		iw = 1
	}
	if ih < 1 {
		ih = 1
	}
	return iw, ih, nil
}

func ensureSVGNamespace(svgBytes []byte) []byte {
	i := 0
	for i < len(svgBytes) {
		lt := bytes.IndexByte(svgBytes[i:], '<')
		if lt < 0 {
			return svgBytes
		}
		pos := i + lt
		rest := svgBytes[pos:]
		if bytes.HasPrefix(rest, []byte("<!--")) {
			end := bytes.Index(rest[4:], []byte("-->"))
			if end < 0 {
				return svgBytes
			}
			i = pos + 4 + end + 3
			continue
		}
		if bytes.HasPrefix(rest, []byte("<?")) || bytes.HasPrefix(rest, []byte("<!")) {
			end := bytes.IndexByte(rest[2:], '>')
			if end < 0 {
				return svgBytes
			}
			i = pos + 2 + end + 1
			continue
		}
		if len(rest) < 4 || !strings.EqualFold(string(rest[:4]), "<svg") {
			return svgBytes
		}
		if len(rest) > 4 && rest[4] != '>' && rest[4] != '/' && rest[4] != ' ' && rest[4] != '\t' && rest[4] != '\n' && rest[4] != '\r' {
			return svgBytes
		}
		gt := bytes.IndexByte(rest, '>')
		if gt < 0 {
			return svgBytes
		}
		openTag := rest[:gt]
		if hasDefaultXMLNS(openTag) {
			return svgBytes
		}
		insertAt := pos + 4
		const ns = ` xmlns="http://www.w3.org/2000/svg"`
		out := make([]byte, 0, len(svgBytes)+len(ns))
		out = append(out, svgBytes[:insertAt]...)
		out = append(out, ns...)
		out = append(out, svgBytes[insertAt:]...)
		return out
	}
	return svgBytes
}

func hasDefaultXMLNS(openTag []byte) bool {
	for i := 0; i+5 < len(openTag); i++ {
		if openTag[i] != ' ' && openTag[i] != '\t' && openTag[i] != '\n' && openTag[i] != '\r' {
			continue
		}
		j := i + 1
		for j < len(openTag) && (openTag[j] == ' ' || openTag[j] == '\t' || openTag[j] == '\n' || openTag[j] == '\r') {
			j++
		}
		if j+5 <= len(openTag) && string(openTag[j:j+5]) == "xmlns" {
			k := j + 5
			for k < len(openTag) && (openTag[k] == ' ' || openTag[k] == '\t' || openTag[k] == '\n' || openTag[k] == '\r') {
				k++
			}
			if k < len(openTag) && openTag[k] == '=' {
				return true
			}
		}
	}
	return false
}

func containsCJK(b []byte) bool {
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if r >= 0x80 && (unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)) {
			return true
		}
		b = b[size:]
	}
	return false
}

func checkCJKFontAvailability(svgBytes []byte, fonts FontSet) error {
	if containsCJK(svgBytes) && len(fonts.CJK) == 0 {
		return errors.New("SVG contains CJK text, but no CJK system font was found; install a CJK font package such as fonts-noto-cjk and retry")
	}
	return nil
}

func decodedWasmBytes() ([]byte, error) {
	wasmBytesOnce.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(resvgWasmGZ))
		if err != nil {
			wasmBytesErr = err
			return
		}
		defer zr.Close()
		wasmBytesData, wasmBytesErr = io.ReadAll(zr)
	})
	return wasmBytesData, wasmBytesErr
}

func getEngine(ctx context.Context) (*wasmEngine, error) {
	cacheDir := ResolveCacheDir()

	engineMu.Lock()
	defer engineMu.Unlock()

	if activeEngine != nil && activeEngine.cacheDir == cacheDir {
		return activeEngine, nil
	}

	eng, err := newWasmEngine(ctx, cacheDir)
	if err != nil {
		return nil, err
	}
	if activeEngine != nil {
		_ = activeEngine.close(ctx)
	}
	activeEngine = eng
	return eng, nil
}

func newWasmEngine(ctx context.Context, cacheDir string) (*wasmEngine, error) {
	wasmBytes, err := decodedWasmBytes()
	if err != nil {
		return nil, fmt.Errorf("decompress resvg wasm: %w", err)
	}

	var compCache wazero.CompilationCache
	if err := os.MkdirAll(cacheDir, 0o755); err == nil {
		if diskCache, cerr := wazero.NewCompilationCacheWithDir(cacheDir); cerr == nil {
			compCache = diskCache
		}
	}
	if compCache == nil {
		compCache = wazero.NewCompilationCache()
	}

	cfg := newCompilerOrInterpreterConfig().WithCompilationCache(compCache)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		_ = rt.Close(ctx)
		_ = compCache.Close(ctx)
		return nil, fmt.Errorf("instantiate wasi: %w", err)
	}

	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		_ = rt.Close(ctx)
		_ = compCache.Close(ctx)
		return nil, fmt.Errorf("compile resvg wasm: %w", err)
	}

	return &wasmEngine{
		cacheDir: cacheDir,
		runtime:  rt,
		compiled: compiled,
		cache:    compCache,
	}, nil
}

func newCompilerOrInterpreterConfig() (cfg wazero.RuntimeConfig) {
	defer func() {
		if recover() != nil {
			cfg = wazero.NewRuntimeConfigInterpreter()
		}
	}()
	return wazero.NewRuntimeConfigCompiler()
}

func (e *wasmEngine) close(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.baseInst != nil {
		_ = e.baseInst.close(ctx)
		e.baseInst = nil
	}
	if e.cjkInst != nil {
		_ = e.cjkInst.close(ctx)
		e.cjkInst = nil
	}
	err1 := e.runtime.Close(ctx)
	err2 := e.cache.Close(ctx)
	if err1 != nil {
		return err1
	}
	return err2
}

func (e *wasmEngine) render(ctx context.Context, svgBytes []byte, width int, height int, needsCJK bool) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	var instPtr **rendererInstance
	if needsCJK {
		instPtr = &e.cjkInst
	} else {
		instPtr = &e.baseInst
	}

	if *instPtr == nil {
		inst, err := e.newRendererInstance(ctx, needsCJK)
		if err != nil {
			return nil, err
		}
		*instPtr = inst
	}

	out, err := (*instPtr).render(ctx, svgBytes, uint32(width), uint32(height))
	if err != nil {
		_ = (*instPtr).close(ctx)
		*instPtr = nil
		return nil, err
	}
	return out, nil
}

func (e *wasmEngine) newRendererInstance(ctx context.Context, withCJK bool) (*rendererInstance, error) {
	var stderr bytes.Buffer
	modCfg := wazero.NewModuleConfig().
		WithName("").
		WithStdout(io.Discard).
		WithStderr(&stderr)

	mod, err := e.runtime.InstantiateModule(ctx, e.compiled, modCfg)
	if err != nil {
		return nil, fmt.Errorf("instantiate resvg module: %w", err)
	}

	newFn := mod.ExportedFunction("__renderer_new")
	if newFn == nil {
		_ = mod.Close(ctx)
		return nil, errors.New("missing __renderer_new export")
	}
	ret, err := newFn.Call(ctx)
	if err != nil || len(ret) != 1 {
		_ = mod.Close(ctx)
		return nil, fmt.Errorf("call __renderer_new: %w", err)
	}

	inst := &rendererInstance{
		mod:    mod,
		stderr: &stderr,
		ptr:    api.DecodeI32(ret[0]),
	}

	fonts := DiscoverFonts()
	for _, p := range fonts.Latin {
		if data, rerr := readFontCached(p); rerr == nil {
			if lerr := inst.loadFontData(ctx, data); lerr != nil {
				_ = inst.close(ctx)
				return nil, lerr
			}
		}
	}
	for _, p := range fonts.Mono {
		if data, rerr := readFontCached(p); rerr == nil {
			if lerr := inst.loadFontData(ctx, data); lerr != nil {
				_ = inst.close(ctx)
				return nil, lerr
			}
		}
	}
	if withCJK {
		for _, p := range fonts.CJK {
			if data, rerr := readFontCached(p); rerr == nil {
				if lerr := inst.loadFontData(ctx, data); lerr != nil {
					_ = inst.close(ctx)
					return nil, lerr
				}
			}
		}
		inst.cjkLoaded = true
	}

	if fonts.PrimaryFamily != "" {
		if serr := inst.setFontFamily(ctx, fonts.PrimaryFamily); serr != nil {
			_ = inst.close(ctx)
			return nil, serr
		}
	}

	return inst, nil
}

func (r *rendererInstance) close(ctx context.Context) error {
	if fn := r.mod.ExportedFunction("__renderer_delete"); fn != nil && r.ptr != 0 {
		_, _ = fn.Call(ctx, api.EncodeI32(r.ptr))
		r.ptr = 0
	}
	return r.mod.Close(ctx)
}

func (r *rendererInstance) mallocWrite(ctx context.Context, data []byte) (uint32, error) {
	fn := r.mod.ExportedFunction("__wasm_bytes_malloc")
	if fn == nil {
		return 0, errors.New("missing __wasm_bytes_malloc export")
	}
	ret, err := fn.Call(ctx, api.EncodeI32(int32(len(data))))
	if err != nil || len(ret) != 1 || ret[0] == 0 {
		return 0, fmt.Errorf("wasm malloc(%d) failed: %w", len(data), err)
	}
	ptr := uint32(api.DecodeI32(ret[0]))
	if !r.mod.Memory().Write(ptr, data) {
		return 0, errors.New("wasm memory write out of range")
	}
	return ptr, nil
}

func (r *rendererInstance) free(ctx context.Context, ptr uint32, size int) {
	if fn := r.mod.ExportedFunction("__wasm_bytes_free"); fn != nil {
		_, _ = fn.Call(ctx, api.EncodeI32(int32(ptr)), api.EncodeI32(int32(size)))
	}
}

func (r *rendererInstance) loadFontData(ctx context.Context, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	fn := r.mod.ExportedFunction("__renderer_fontdb_load_font_data")
	if fn == nil {
		return errors.New("missing __renderer_fontdb_load_font_data export")
	}
	ptr, err := r.mallocWrite(ctx, data)
	if err != nil {
		return err
	}
	_, err = fn.Call(ctx, api.EncodeI32(r.ptr), api.EncodeI32(int32(ptr)), api.EncodeI32(int32(len(data))))
	return err
}

func (r *rendererInstance) setFontFamily(ctx context.Context, family string) error {
	fn := r.mod.ExportedFunction("__renderer_options_font_family")
	if fn == nil {
		return errors.New("missing __renderer_options_font_family export")
	}
	data := []byte(family)
	ptr, err := r.mallocWrite(ctx, data)
	if err != nil {
		return err
	}
	_, err = fn.Call(ctx, api.EncodeI32(r.ptr), api.EncodeI32(int32(ptr)), api.EncodeI32(int32(len(data))))
	return err
}

func (r *rendererInstance) render(ctx context.Context, svgBytes []byte, width uint32, height uint32) ([]byte, error) {
	r.stderr.Reset()
	fn := r.mod.ExportedFunction("__renderer_render")
	if fn == nil {
		return nil, errors.New("missing __renderer_render export")
	}
	ptr, err := r.mallocWrite(ctx, svgBytes)
	if err != nil {
		return nil, err
	}
	ret, err := fn.Call(
		ctx,
		api.EncodeI32(r.ptr),
		api.EncodeI32(int32(ptr)),
		api.EncodeI32(int32(len(svgBytes))),
		api.EncodeU32(width),
		api.EncodeU32(height),
	)
	if err != nil {
		msg := strings.TrimSpace(r.stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("resvg render failed: %s: %w", msg, err)
		}
		return nil, fmt.Errorf("resvg render failed: %w", err)
	}
	if len(ret) != 1 {
		return nil, errors.New("resvg render returned invalid tuple")
	}

	retPtr := uint32(ret[0] >> 32)
	retLen := uint32(ret[0])
	defer r.free(ctx, retPtr, int(retLen))

	raw, ok := r.mod.Memory().Read(retPtr, retLen)
	if !ok {
		return nil, errors.New("resvg render output out of memory range")
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	return out, nil
}

func parseColor(raw string) (color.NRGBA, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "white":
		return color.NRGBA{R: 255, G: 255, B: 255, A: 255}, nil
	case "black":
		return color.NRGBA{R: 0, G: 0, B: 0, A: 255}, nil
	case "transparent":
		return color.NRGBA{}, nil
	}
	if !strings.HasPrefix(s, "#") {
		return color.NRGBA{}, fmt.Errorf("unsupported background color %q", raw)
	}
	hexPart := s[1:]
	switch len(hexPart) {
	case 3:
		r, err1 := strconv.ParseUint(hexPart[0:1]+hexPart[0:1], 16, 8)
		g, err2 := strconv.ParseUint(hexPart[1:2]+hexPart[1:2], 16, 8)
		b, err3 := strconv.ParseUint(hexPart[2:3]+hexPart[2:3], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return color.NRGBA{}, fmt.Errorf("invalid hex color %q", raw)
		}
		return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}, nil
	case 6:
		r, err1 := strconv.ParseUint(hexPart[0:2], 16, 8)
		g, err2 := strconv.ParseUint(hexPart[2:4], 16, 8)
		b, err3 := strconv.ParseUint(hexPart[4:6], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return color.NRGBA{}, fmt.Errorf("invalid hex color %q", raw)
		}
		return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}, nil
	case 8:
		r, err1 := strconv.ParseUint(hexPart[0:2], 16, 8)
		g, err2 := strconv.ParseUint(hexPart[2:4], 16, 8)
		b, err3 := strconv.ParseUint(hexPart[4:6], 16, 8)
		a, err4 := strconv.ParseUint(hexPart[6:8], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			return color.NRGBA{}, fmt.Errorf("invalid hex color %q", raw)
		}
		return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: uint8(a)}, nil
	default:
		return color.NRGBA{}, fmt.Errorf("invalid hex color %q", raw)
	}
}

func compositeBackground(pngBytes []byte, bg color.NRGBA) ([]byte, error) {
	fg, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, err
	}
	bounds := fg.Bounds()
	canvas := image.NewNRGBA(bounds)
	draw.Draw(canvas, bounds, image.NewUniform(bg), image.Point{}, draw.Src)
	draw.Draw(canvas, bounds, fg, bounds.Min, draw.Over)

	var out bytes.Buffer
	if err := png.Encode(&out, canvas); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func verifyPNGOutput(pngBytes []byte, expectedW int, expectedH int) error {
	if len(pngBytes) < len(pngSignature) || !bytes.Equal(pngBytes[:len(pngSignature)], pngSignature) {
		return errors.New("rendered output is not a valid png")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil {
		return fmt.Errorf("decode rendered png header: %w", err)
	}
	if cfg.Width != expectedW || cfg.Height != expectedH {
		return fmt.Errorf("unexpected rendered png dimensions %dx%d (want %dx%d)", cfg.Width, cfg.Height, expectedW, expectedH)
	}
	return nil
}
