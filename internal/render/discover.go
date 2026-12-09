package render

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

const maxPlistBytes = 2 * 1024 * 1024

var safeBundleIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func DiscoverBrowser(getenv func(string) string) (string, error) {
	allowHostHome := getenv == nil
	if getenv == nil {
		getenv = os.Getenv
	}
	if strings.TrimSpace(getenv("BLUEPRINT_NO_BROWSER")) == "1" {
		return "", fmt.Errorf("%w: disabled by BLUEPRINT_NO_BROWSER", ErrBrowserUnavailable)
	}
	home := resolveHome(getenv, allowHostHome)
	var candidate string
	switch runtime.GOOS {
	case "darwin":
		appDirs := []string{"/Applications"}
		var lsPlist string
		if home != "" {
			appDirs = append(appDirs, filepath.Join(home, "Applications"))
			lsPlist = filepath.Join(home, "Library", "Preferences", "com.apple.LaunchServices", "com.apple.launchservices.secure.plist")
		}
		candidate = discoverMacBrowser(appDirs, lsPlist, findMacAppByBundleID)
	case "linux":
		candidate = discoverLinuxBrowser(getenv, home)
	case "windows":
		candidate = discoverWindowsBrowser(getenv)
	}
	if candidate != "" {
		return candidate, nil
	}
	return "", fmt.Errorf("%w: no local Chromium-based browser found", ErrBrowserUnavailable)
}

func resolveHome(getenv func(string) string, allowHostHome bool) string {
	home := strings.TrimSpace(getenv("HOME"))
	if home == "" && runtime.GOOS == "windows" {
		home = strings.TrimSpace(getenv("USERPROFILE"))
	}
	if home == "" && allowHostHome {
		if h, err := os.UserHomeDir(); err == nil {
			home = strings.TrimSpace(h)
		}
	}
	return home
}

func readPlistXMLBytes(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxPlistBytes {
		return nil, os.ErrInvalid
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(data, []byte("bplist")) {
		if runtime.GOOS != "darwin" {
			return nil, os.ErrInvalid
		}
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-convert", "xml1", "-o", "-", path).Output()
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	return data, nil
}

func parsePlistXML(data []byte) (any, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local == "plist" {
			return parsePlistNextValue(dec)
		}
		return parsePlistElement(dec, start)
	}
}

func parsePlistNextValue(dec *xml.Decoder) (any, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return parsePlistElement(dec, t)
		case xml.EndElement:
			return nil, nil
		}
	}
}

func parsePlistElement(dec *xml.Decoder, start xml.StartElement) (any, error) {
	switch start.Name.Local {
	case "dict":
		m := map[string]any{}
		for {
			tok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.EndElement:
				return m, nil
			case xml.StartElement:
				if t.Name.Local != "key" {
					if err := dec.Skip(); err != nil {
						return nil, err
					}
					continue
				}
				var key string
				if err := dec.DecodeElement(&key, &t); err != nil {
					return nil, err
				}
				val, err := parsePlistNextValue(dec)
				if err != nil {
					return nil, err
				}
				m[key] = val
			}
		}
	case "array":
		var list []any
		for {
			tok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.EndElement:
				return list, nil
			case xml.StartElement:
				val, err := parsePlistElement(dec, t)
				if err != nil {
					return nil, err
				}
				list = append(list, val)
			}
		}
	case "string":
		var s string
		if err := dec.DecodeElement(&s, &start); err != nil {
			return nil, err
		}
		return s, nil
	case "true":
		if err := dec.Skip(); err != nil {
			return nil, err
		}
		return true, nil
	case "false":
		if err := dec.Skip(); err != nil {
			return nil, err
		}
		return false, nil
	default:
		if err := dec.Skip(); err != nil && err != io.EOF {
			return nil, err
		}
		return nil, nil
	}
}

type macAppInfo struct {
	BundleID       string
	Executable     string
	HasHTTPHandler bool
}

func parseMacAppInfoPlist(appDir string) (macAppInfo, bool) {
	data, err := readPlistXMLBytes(filepath.Join(appDir, "Contents", "Info.plist"))
	if err != nil {
		return macAppInfo{}, false
	}
	root, err := parsePlistXML(data)
	if err != nil {
		return macAppInfo{}, false
	}
	dict, ok := root.(map[string]any)
	if !ok {
		return macAppInfo{}, false
	}
	var info macAppInfo
	if v, ok := dict["CFBundleIdentifier"].(string); ok {
		info.BundleID = strings.TrimSpace(v)
	}
	if v, ok := dict["CFBundleExecutable"].(string); ok {
		info.Executable = strings.TrimSpace(v)
	}
	if urlTypes, ok := dict["CFBundleURLTypes"].([]any); ok {
		for _, item := range urlTypes {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			schemes, ok := entry["CFBundleURLSchemes"].([]any)
			if !ok {
				continue
			}
			for _, rawScheme := range schemes {
				s, ok := rawScheme.(string)
				if !ok {
					continue
				}
				lower := strings.ToLower(strings.TrimSpace(s))
				if lower == "http" || lower == "https" {
					info.HasHTTPHandler = true
					break
				}
			}
			if info.HasHTTPHandler {
				break
			}
		}
	}
	return info, true
}

func parseDefaultMacBrowserBundleID(plistPath string) string {
	if plistPath == "" {
		return ""
	}
	data, err := readPlistXMLBytes(plistPath)
	if err != nil {
		return ""
	}
	root, err := parsePlistXML(data)
	if err != nil {
		return ""
	}
	dict, ok := root.(map[string]any)
	if !ok {
		return ""
	}
	handlers, ok := dict["LSHandlers"].([]any)
	if !ok {
		return ""
	}
	var httpID string
	for _, item := range handlers {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		scheme, _ := entry["LSHandlerURLScheme"].(string)
		role, _ := entry["LSHandlerRoleAll"].(string)
		role = strings.TrimSpace(role)
		if role == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(scheme)) {
		case "https":
			return role
		case "http":
			if httpID == "" {
				httpID = role
			}
		}
	}
	return httpID
}

func hasMacChromiumFrameworkSignature(appDir string) bool {
	frameworksDir := filepath.Join(appDir, "Contents", "Frameworks")
	if _, err := os.Stat(filepath.Join(frameworksDir, "Electron Framework.framework")); err == nil {
		return false
	}
	entries, err := os.ReadDir(frameworksDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".framework") {
			continue
		}
		if strings.EqualFold(name, "Chromium Framework.framework") {
			return true
		}
		fwPath := filepath.Join(frameworksDir, name)
		if _, err := os.Stat(filepath.Join(fwPath, "Helpers", "chrome_crashpad_handler")); err == nil {
			return true
		}
		versionsDir := filepath.Join(fwPath, "Versions")
		verEntries, err := os.ReadDir(versionsDir)
		if err != nil {
			continue
		}
		for _, ver := range verEntries {
			if _, err := os.Stat(filepath.Join(versionsDir, ver.Name(), "Helpers", "chrome_crashpad_handler")); err == nil {
				return true
			}
		}
	}
	return false
}

func inspectMacChromiumBrowserApp(appDir string) (string, macAppInfo, bool) {
	info, ok := parseMacAppInfoPlist(appDir)
	if !ok || !info.HasHTTPHandler {
		return "", macAppInfo{}, false
	}
	if !hasMacChromiumFrameworkSignature(appDir) {
		return "", info, false
	}
	macosDir := filepath.Join(appDir, "Contents", "MacOS")
	var execName string
	if info.Executable != "" && !strings.ContainsAny(info.Executable, `/\`) && info.Executable != "." && info.Executable != ".." {
		execName = info.Executable
	} else {
		execName = strings.TrimSuffix(filepath.Base(appDir), filepath.Ext(appDir))
	}
	candidate := filepath.Join(macosDir, execName)
	if !isExecutableFile(candidate) || isForbiddenBrowserName(candidate) {
		return "", info, false
	}
	return candidate, info, true
}

func findMacAppByBundleID(bundleID string) string {
	if runtime.GOOS != "darwin" || !safeBundleIDPattern.MatchString(bundleID) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	query := fmt.Sprintf(`kMDItemCFBundleIdentifier == "%s"`, bundleID)
	out, err := exec.CommandContext(ctx, "/usr/bin/mdfind", query).Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		appPath := strings.TrimSpace(line)
		if appPath != "" && strings.HasSuffix(strings.ToLower(appPath), ".app") {
			if info, statErr := os.Stat(appPath); statErr == nil && info.IsDir() {
				return appPath
			}
		}
	}
	return ""
}

func listMacAppBundles(appDirs []string) []string {
	var bundles []string
	for _, dir := range appDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var names []string
		for _, entry := range entries {
			if strings.HasSuffix(strings.ToLower(entry.Name()), ".app") {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			bundles = append(bundles, filepath.Join(dir, name))
		}
	}
	return bundles
}

func discoverMacBrowser(appDirs []string, launchServicesPlist string, lookupByBundleID func(string) string) string {
	bundles := listMacAppBundles(appDirs)
	defaultID := parseDefaultMacBrowserBundleID(launchServicesPlist)
	if defaultID != "" {
		for _, appDir := range bundles {
			if exe, info, ok := inspectMacChromiumBrowserApp(appDir); ok && strings.EqualFold(info.BundleID, defaultID) {
				return exe
			}
		}
		if lookupByBundleID != nil {
			if located := lookupByBundleID(defaultID); located != "" {
				if exe, _, ok := inspectMacChromiumBrowserApp(located); ok {
					return exe
				}
			}
		}
	}
	preferredNames := []string{
		"Google Chrome.app",
		"Chromium.app",
		"Microsoft Edge.app",
		"Brave Browser.app",
		"Arc.app",
	}
	seen := map[string]struct{}{}
	for _, dir := range appDirs {
		for _, name := range preferredNames {
			appDir := filepath.Join(dir, name)
			seen[appDir] = struct{}{}
			if exe, _, ok := inspectMacChromiumBrowserApp(appDir); ok {
				return exe
			}
		}
	}
	for _, appDir := range bundles {
		if _, checked := seen[appDir]; checked {
			continue
		}
		if exe, _, ok := inspectMacChromiumBrowserApp(appDir); ok {
			return exe
		}
	}
	return ""
}

func parseDesktopExecAndIsBrowser(content string) (string, bool) {
	inDesktopEntry := false
	var execVal, categories, mimeType string
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inDesktopEntry = line == "[Desktop Entry]"
			continue
		}
		if !inDesktopEntry {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "Exec":
			if execVal == "" {
				execVal = strings.TrimSpace(val)
			}
		case "Categories":
			categories = strings.TrimSpace(val)
		case "MimeType":
			mimeType = strings.TrimSpace(val)
		}
	}
	exe := extractCommandToken(execVal)
	if exe == "" {
		return "", false
	}
	isBrowser := strings.Contains(categories, "WebBrowser") ||
		strings.Contains(mimeType, "x-scheme-handler/http")
	return exe, isBrowser
}

func extractCommandToken(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if s[0] == '"' || s[0] == '\'' {
		quote := s[0]
		end := strings.IndexByte(s[1:], quote)
		if end > 0 {
			return strings.TrimSpace(s[1 : 1+end])
		}
		return ""
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func hasElectronMarkers(dir string) bool {
	for _, rel := range []string{
		filepath.Join("resources", "app.asar"),
		filepath.Join("resources", "default_app.asar"),
		filepath.Join("resources", "electron.asar"),
		filepath.Join("resources", "app", "package.json"),
		"LICENSE.electron.txt",
	} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err == nil {
			return true
		}
	}
	return false
}

func isNativeLinuxChromiumBinary(path string) bool {
	if path == "" || isForbiddenBrowserName(path) || !isExecutableFile(path) {
		return false
	}
	resolved := path
	if sym, err := filepath.EvalSymlinks(path); err == nil {
		resolved = sym
	}
	if isForbiddenBrowserName(resolved) {
		return false
	}
	dir := filepath.Dir(resolved)
	if hasElectronMarkers(dir) {
		return false
	}
	for _, marker := range []string{"chrome_crashpad_handler", "chrome-sandbox", "v8_context_snapshot.bin"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	base := strings.ToLower(filepath.Base(resolved))
	for _, prefix := range []string{"google-chrome", "chromium", "microsoft-edge", "brave", "vivaldi", "helium", "thorium"} {
		if strings.HasPrefix(base, prefix) {
			return true
		}
	}
	return false
}

func linuxApplicationDirs(getenv func(string) string, home string) []string {
	var dirs []string
	if xdg := strings.TrimSpace(getenv("XDG_DATA_HOME")); xdg != "" {
		dirs = append(dirs, filepath.Join(xdg, "applications"))
	} else if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "share", "applications"))
	}
	dirs = append(dirs,
		"/usr/local/share/applications",
		"/usr/share/applications",
		"/var/lib/flatpak/exports/share/applications",
		"/var/lib/snapd/desktop/applications",
	)
	return dirs
}

func resolveDesktopExecutable(execToken string) string {
	if execToken == "" {
		return ""
	}
	if filepath.IsAbs(execToken) {
		return execToken
	}
	if looked, err := exec.LookPath(execToken); err == nil {
		return looked
	}
	return ""
}

func discoverLinuxBrowser(getenv func(string) string, home string) string {
	appDirs := linuxApplicationDirs(getenv, home)
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "xdg-settings", "get", "default-web-browser").Output(); err == nil {
		desktopFile := strings.TrimSpace(string(out))
		if desktopFile != "" && !strings.ContainsAny(desktopFile, `/\`) {
			for _, dir := range appDirs {
				if data, readErr := os.ReadFile(filepath.Join(dir, desktopFile)); readErr == nil {
					if tok, _ := parseDesktopExecAndIsBrowser(string(data)); tok != "" {
						if resolved := resolveDesktopExecutable(tok); isNativeLinuxChromiumBinary(resolved) {
							return resolved
						}
					}
					break
				}
			}
		}
	}
	for _, candidate := range []string{
		"/usr/bin/google-chrome",
		"/usr/bin/google-chrome-stable",
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
		"/usr/bin/microsoft-edge",
		"/usr/bin/microsoft-edge-stable",
		"/usr/bin/brave-browser",
		"/usr/bin/brave-browser-stable",
		"/usr/bin/vivaldi",
		"/usr/bin/vivaldi-stable",
		"/usr/local/bin/google-chrome",
		"/usr/local/bin/chromium",
	} {
		if isNativeLinuxChromiumBinary(candidate) {
			return candidate
		}
	}
	for _, name := range []string{
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"microsoft-edge",
		"microsoft-edge-stable",
		"brave-browser",
		"brave-browser-stable",
		"vivaldi",
		"vivaldi-stable",
	} {
		if path, err := exec.LookPath(name); err == nil && isNativeLinuxChromiumBinary(path) {
			return path
		}
	}
	for _, dir := range appDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var names []string
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".desktop") {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			data, readErr := os.ReadFile(filepath.Join(dir, name))
			if readErr != nil {
				continue
			}
			tok, isBrowser := parseDesktopExecAndIsBrowser(string(data))
			if !isBrowser {
				continue
			}
			if resolved := resolveDesktopExecutable(tok); isNativeLinuxChromiumBinary(resolved) {
				return resolved
			}
		}
	}
	return ""
}

func parseRegQueryValue(output string) string {
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		for _, regType := range []string{"REG_SZ", "REG_EXPAND_SZ"} {
			if idx := strings.Index(line, regType); idx >= 0 {
				return strings.TrimSpace(line[idx+len(regType):])
			}
		}
	}
	return ""
}

func isNativeWindowsChromiumBinary(exePath string) bool {
	if exePath == "" || isForbiddenBrowserName(exePath) || !isExecutableFile(exePath) {
		return false
	}
	dir := filepath.Dir(exePath)
	if hasElectronMarkers(dir) {
		return false
	}
	for _, marker := range []string{"chrome_elf.dll", "chrome_crashpad_handler.exe"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		for _, marker := range []string{"chrome_elf.dll", "chrome_crashpad_handler.exe"} {
			if _, err := os.Stat(filepath.Join(dir, entry.Name(), marker)); err == nil {
				return true
			}
		}
	}
	return false
}

func queryWindowsReg(args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "reg.exe", args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func discoverWindowsBrowser(getenv func(string) string) string {
	if out := queryWindowsReg("query", `HKCU\Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`, "/v", "ProgId"); out != "" {
		progID := parseRegQueryValue(out)
		if progID != "" && safeBundleIDPattern.MatchString(progID) {
			cmdOut := queryWindowsReg("query", `HKCR\`+progID+`\shell\open\command`, "/ve")
			if exe := extractCommandToken(parseRegQueryValue(cmdOut)); isNativeWindowsChromiumBinary(exe) {
				return exe
			}
		}
	}
	var roots []string
	for _, key := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)", "LOCALAPPDATA"} {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			roots = append(roots, v)
		}
	}
	rels := []string{
		`Google\Chrome\Application\chrome.exe`,
		`Microsoft\Edge\Application\msedge.exe`,
		`Chromium\Application\chrome.exe`,
		`BraveSoftware\Brave-Browser\Application\brave.exe`,
		`Vivaldi\Application\vivaldi.exe`,
		`Citro Labs\ego lite\Application\ego lite.exe`,
	}
	for _, root := range roots {
		for _, rel := range rels {
			candidate := filepath.Join(root, rel)
			if isNativeWindowsChromiumBinary(candidate) {
				return candidate
			}
		}
	}
	for _, hive := range []string{`HKCU\Software\Clients\StartMenuInternet`, `HKLM\Software\Clients\StartMenuInternet`} {
		subOut := queryWindowsReg("query", hive)
		for _, rawLine := range strings.Split(subOut, "\n") {
			subKey := strings.TrimSpace(rawLine)
			if !strings.HasPrefix(subKey, "HKEY_") {
				continue
			}
			cmdOut := queryWindowsReg("query", subKey+`\shell\open\command`, "/ve")
			if exe := extractCommandToken(parseRegQueryValue(cmdOut)); isNativeWindowsChromiumBinary(exe) {
				return exe
			}
		}
	}
	return ""
}
