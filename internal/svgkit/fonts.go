package svgkit

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

type FontSet struct {
	PrimaryFamily string
	Latin         []string
	Mono          []string
	CJK           []string
}

var (
	discoverFontsOnce sync.Once
	discoveredFonts   FontSet

	fontDataMu    sync.Mutex
	fontDataCache = map[string][]byte{}
)

func DiscoverFonts() FontSet {
	discoverFontsOnce.Do(func() {
		discoveredFonts = discoverSystemFonts()
	})
	return discoveredFonts
}

func discoverSystemFonts() FontSet {
	var fs FontSet
	switch runtime.GOOS {
	case "darwin":
		fs = discoverDarwinFonts()
	case "linux":
		fs = discoverLinuxFonts()
	case "windows":
		fs = discoverWindowsFonts()
	}
	return fs
}

func discoverDarwinFonts() FontSet {
	var fs FontSet
	latinCandidates := []struct {
		path   string
		family string
	}{
		{"/System/Library/Fonts/Supplemental/Arial.ttf", "Arial"},
		{"/System/Library/Fonts/Helvetica.ttc", "Helvetica"},
		{"/System/Library/Fonts/HelveticaNeue.ttc", "Helvetica Neue"},
		{"/System/Library/Fonts/SFNS.ttf", "System Font"},
	}
	for _, c := range latinCandidates {
		if fileExists(c.path) {
			fs.Latin = append(fs.Latin, c.path)
			if fs.PrimaryFamily == "" {
				fs.PrimaryFamily = c.family
			}
			break
		}
	}
	for _, bold := range []string{
		"/System/Library/Fonts/Supplemental/Arial Bold.ttf",
		"/System/Library/Fonts/Supplemental/Times New Roman.ttf",
	} {
		if fileExists(bold) {
			fs.Latin = append(fs.Latin, bold)
		}
	}

	for _, mono := range []string{
		"/System/Library/Fonts/Supplemental/Courier New.ttf",
		"/System/Library/Fonts/Menlo.ttc",
		"/System/Library/Fonts/Courier.ttc",
	} {
		if fileExists(mono) {
			fs.Mono = append(fs.Mono, mono)
			break
		}
	}

	for _, cjk := range []string{
		"/System/Library/Fonts/Hiragino Sans GB.ttc",
		"/System/Library/Fonts/STHeiti Light.ttc",
		"/System/Library/Fonts/STHeiti Medium.ttc",
		"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
	} {
		if fileExists(cjk) {
			fs.CJK = append(fs.CJK, cjk)
			break
		}
	}
	return fs
}

func discoverLinuxFonts() FontSet {
	var fs FontSet
	home, _ := os.UserHomeDir()
	roots := []string{
		"/usr/share/fonts",
		"/usr/local/share/fonts",
	}
	if home != "" {
		roots = append(roots,
			filepath.Join(home, ".local", "share", "fonts"),
			filepath.Join(home, ".fonts"),
		)
	}

	latinCandidates := []struct {
		rel    string
		family string
	}{
		{"truetype/dejavu/DejaVuSans.ttf", "DejaVu Sans"},
		{"dejavu/DejaVuSans.ttf", "DejaVu Sans"},
		{"truetype/liberation/LiberationSans-Regular.ttf", "Liberation Sans"},
		{"liberation/LiberationSans-Regular.ttf", "Liberation Sans"},
		{"truetype/noto/NotoSans-Regular.ttf", "Noto Sans"},
		{"noto/NotoSans-Regular.ttf", "Noto Sans"},
		{"truetype/ubuntu/Ubuntu-R.ttf", "Ubuntu"},
		{"truetype/freefont/FreeSans.ttf", "FreeSans"},
	}
	for _, c := range latinCandidates {
		if p := findUnderRoots(roots, c.rel); p != "" {
			fs.Latin = append(fs.Latin, p)
			fs.PrimaryFamily = c.family
			break
		}
	}
	if bold := findUnderRoots(roots, "truetype/dejavu/DejaVuSans-Bold.ttf"); bold != "" {
		fs.Latin = append(fs.Latin, bold)
	} else if bold := findUnderRoots(roots, "dejavu/DejaVuSans-Bold.ttf"); bold != "" {
		fs.Latin = append(fs.Latin, bold)
	}

	for _, rel := range []string{
		"truetype/dejavu/DejaVuSansMono.ttf",
		"dejavu/DejaVuSansMono.ttf",
		"truetype/liberation/LiberationMono-Regular.ttf",
		"liberation/LiberationMono-Regular.ttf",
		"truetype/noto/NotoSansMono-Regular.ttf",
		"noto/NotoSansMono-Regular.ttf",
	} {
		if p := findUnderRoots(roots, rel); p != "" {
			fs.Mono = append(fs.Mono, p)
			break
		}
	}

	for _, rel := range []string{
		"opentype/noto/NotoSansCJK-Regular.ttc",
		"opentype/noto/NotoSansCJKsc-Regular.otf",
		"truetype/noto/NotoSansCJK-Regular.ttc",
		"noto-cjk/NotoSansCJK-Regular.ttc",
		"google-noto-cjk/NotoSansCJK-Regular.ttc",
		"google-noto-sans-cjk-fonts/NotoSansCJK-Regular.ttc",
		"opentype/noto/NotoSansSC-Regular.otf",
		"truetype/noto/NotoSansSC-Regular.ttf",
		"truetype/wqy/wqy-zenhei.ttc",
		"wqy-zenhei/wqy-zenhei.ttc",
		"truetype/wqy/wqy-microhei.ttc",
		"wqy-microhei/wqy-microhei.ttc",
		"truetype/droid/DroidSansFallbackFull.ttf",
	} {
		if p := findUnderRoots(roots, rel); p != "" {
			fs.CJK = append(fs.CJK, p)
			break
		}
	}

	return fs
}

func discoverWindowsFonts() FontSet {
	var fs FontSet
	roots := []string{`C:\Windows\Fonts`}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		roots = append(roots, filepath.Join(localAppData, "Microsoft", "Windows", "Fonts"))
	}

	latinCandidates := []struct {
		name   string
		family string
	}{
		{"arial.ttf", "Arial"},
		{"segoeui.ttf", "Segoe UI"},
		{"calibri.ttf", "Calibri"},
	}
	for _, c := range latinCandidates {
		if p := findUnderRoots(roots, c.name); p != "" {
			fs.Latin = append(fs.Latin, p)
			fs.PrimaryFamily = c.family
			break
		}
	}
	if bold := findUnderRoots(roots, "arialbd.ttf"); bold != "" {
		fs.Latin = append(fs.Latin, bold)
	}

	for _, name := range []string{"consola.ttf", "cour.ttf"} {
		if p := findUnderRoots(roots, name); p != "" {
			fs.Mono = append(fs.Mono, p)
			break
		}
	}

	for _, name := range []string{"msyh.ttc", "simsun.ttc", "simhei.ttf", "msgothic.ttc", "malgun.ttf"} {
		if p := findUnderRoots(roots, name); p != "" {
			fs.CJK = append(fs.CJK, p)
			break
		}
	}

	return fs
}

func findUnderRoots(roots []string, rel string) string {
	for _, root := range roots {
		candidate := filepath.Join(root, filepath.FromSlash(rel))
		if fileExists(candidate) {
			return candidate
		}
	}
	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func readFontCached(path string) ([]byte, error) {
	fontDataMu.Lock()
	if data, ok := fontDataCache[path]; ok {
		fontDataMu.Unlock()
		return data, nil
	}
	fontDataMu.Unlock()

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	fontDataMu.Lock()
	fontDataCache[path] = data
	fontDataMu.Unlock()
	return data, nil
}
