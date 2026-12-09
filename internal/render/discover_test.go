package render

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func createMockMacApp(t *testing.T, appsDir, appName, bundleID, execName string, schemes []string, withCrashpad, withElectron bool) string {
	t.Helper()
	appDir := filepath.Join(appsDir, appName)
	binPath := filepath.Join(appDir, "Contents", "MacOS", execName)
	if err := os.MkdirAll(filepath.Dir(binPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	var schemeXML string
	if len(schemes) > 0 {
		schemeXML = "<key>CFBundleURLTypes</key><array><dict><key>CFBundleURLSchemes</key><array>"
		for _, s := range schemes {
			schemeXML += "<string>" + s + "</string>"
		}
		schemeXML += "</array></dict></array>"
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>%s</string><key>CFBundleExecutable</key><string>%s</string>%s</dict></plist>`, bundleID, execName, schemeXML)
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Info.plist"), []byte(plist), 0644); err != nil {
		t.Fatal(err)
	}
	if withCrashpad {
		cp := filepath.Join(appDir, "Contents", "Frameworks", "Engine Framework.framework", "Versions", "1.0", "Helpers", "chrome_crashpad_handler")
		if err := os.MkdirAll(filepath.Dir(cp), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cp, []byte("bin"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if withElectron {
		ef := filepath.Join(appDir, "Contents", "Frameworks", "Electron Framework.framework")
		if err := os.MkdirAll(ef, 0755); err != nil {
			t.Fatal(err)
		}
	}
	return binPath
}

func writeLaunchServicesPlist(t *testing.T, path, httpsBundleID string) {
	t.Helper()
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>LSHandlers</key><array><dict><key>LSHandlerURLScheme</key><string>https</string><key>LSHandlerRoleAll</key><string>%s</string></dict></array></dict></plist>`, httpsBundleID)
	if err := os.WriteFile(path, []byte(plist), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverMacBrowserPrefersDefaultNativeChromium(t *testing.T) {
	root := t.TempDir()
	appsDir := filepath.Join(root, "Applications")
	createMockMacApp(t, appsDir, "Google Chrome.app", "com.google.Chrome", "Google Chrome", []string{"http", "https"}, true, false)
	futureBin := createMockMacApp(t, appsDir, "FutureAIBrowser.app", "ai.future.browser", "FutureAIBrowser", []string{"https"}, true, false)
	lsPlist := filepath.Join(root, "launchservices.plist")
	writeLaunchServicesPlist(t, lsPlist, "ai.future.browser")

	got := discoverMacBrowser([]string{appsDir}, lsPlist, nil)
	if got != futureBin {
		t.Fatalf("expected OS default Chromium browser %q to win over Chrome, got %q", futureBin, got)
	}
}

func TestDiscoverMacBrowserSkipsSafariElectronAndNonBrowsers(t *testing.T) {
	root := t.TempDir()
	appsDir := filepath.Join(root, "Applications")
	createMockMacApp(t, appsDir, "Safari.app", "com.apple.Safari", "Safari", []string{"http", "https"}, false, false)
	createMockMacApp(t, appsDir, "FakeChat.app", "com.example.chat", "FakeChat", []string{"http", "https"}, true, true)
	createMockMacApp(t, appsDir, "HelperTool.app", "com.example.helper", "HelperTool", []string{"custom"}, true, false)
	unbrandedBin := createMockMacApp(t, appsDir, "UnbrandedBrowser.app", "org.unbranded.web", "unbranded-bin", []string{"https"}, true, false)
	lsPlist := filepath.Join(root, "launchservices.plist")
	writeLaunchServicesPlist(t, lsPlist, "com.apple.Safari")

	got := discoverMacBrowser([]string{appsDir}, lsPlist, nil)
	if got != unbrandedBin {
		t.Fatalf("expected unbranded native Chromium browser %q, got %q", unbrandedBin, got)
	}
}

func TestLinuxDesktopParsingAndChromiumSignature(t *testing.T) {
	desktop := "[Desktop Entry]\nName=Future Web\nExec=\"/opt/future/browser\" --incognito %U\nCategories=Network;WebBrowser;\n"
	tok, isBrowser := parseDesktopExecAndIsBrowser(desktop)
	if tok != "/opt/future/browser" || !isBrowser {
		t.Fatalf("unexpected desktop parse: tok=%q isBrowser=%t", tok, isBrowser)
	}
	editorDesktop := "[Desktop Entry]\nName=Code Editor\nExec=/opt/editor/code %F\nCategories=Development;IDE;\nMimeType=text/html;text/plain;\n"
	if _, editorIsBrowser := parseDesktopExecAndIsBrowser(editorDesktop); editorIsBrowser {
		t.Fatalf("expected text/html editor desktop entry to be rejected as non-browser")
	}

	root := t.TempDir()
	nativeDir := filepath.Join(root, "native")
	if err := os.MkdirAll(nativeDir, 0755); err != nil {
		t.Fatal(err)
	}
	nativeBin := filepath.Join(nativeDir, "my-browser")
	if err := os.WriteFile(nativeBin, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nativeDir, "chrome_crashpad_handler"), []byte("x"), 0755); err != nil {
		t.Fatal(err)
	}
	if !isNativeLinuxChromiumBinary(nativeBin) {
		t.Fatalf("expected native Linux Chromium binary to pass signature check")
	}

	for _, markerRel := range []string{
		filepath.Join("resources", "app.asar"),
		filepath.Join("resources", "app", "package.json"),
		"LICENSE.electron.txt",
	} {
		electronDir := filepath.Join(root, "electron-"+filepath.Base(markerRel))
		markerPath := filepath.Join(electronDir, markerRel)
		if err := os.MkdirAll(filepath.Dir(markerPath), 0755); err != nil {
			t.Fatal(err)
		}
		electronBin := filepath.Join(electronDir, "chat-app")
		if err := os.WriteFile(electronBin, []byte("#!/bin/sh\n"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(electronDir, "chrome_crashpad_handler"), []byte("x"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(markerPath, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
		if isNativeLinuxChromiumBinary(electronBin) {
			t.Fatalf("expected Linux Electron app with %s to be rejected", markerRel)
		}
	}

	firefoxDir := filepath.Join(root, "firefox")
	if err := os.MkdirAll(firefoxDir, 0755); err != nil {
		t.Fatal(err)
	}
	firefoxBin := filepath.Join(firefoxDir, "firefox")
	if err := os.WriteFile(firefoxBin, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if isNativeLinuxChromiumBinary(firefoxBin) {
		t.Fatalf("expected non-Chromium Firefox binary to be rejected")
	}
}

func TestWindowsRegistryParsingAndChromiumSignature(t *testing.T) {
	regOut := "\nHKEY_CURRENT_USER\\Software\\Microsoft\\Windows\\Shell\\Associations\\UrlAssociations\\https\\UserChoice\n    ProgId    REG_SZ    ChromeHTML\n"
	if got := parseRegQueryValue(regOut); got != "ChromeHTML" {
		t.Fatalf("expected ProgId ChromeHTML, got %q", got)
	}
	cmdOut := "\nHKEY_CLASSES_ROOT\\ChromeHTML\\shell\\open\\command\n    (Default)    REG_SZ    \"C:\\Program Files\\Future\\browser.exe\" -- \"%1\"\n"
	if got := extractCommandToken(parseRegQueryValue(cmdOut)); got != `C:\Program Files\Future\browser.exe` {
		t.Fatalf("expected extracted Windows exe path, got %q", got)
	}

	root := t.TempDir()
	winDir := filepath.Join(root, "App")
	verDir := filepath.Join(winDir, "158.0.0.1")
	if err := os.MkdirAll(verDir, 0755); err != nil {
		t.Fatal(err)
	}
	winExe := filepath.Join(winDir, "future.exe")
	if err := os.WriteFile(winExe, []byte("mz"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(verDir, "chrome_elf.dll"), []byte("dll"), 0644); err != nil {
		t.Fatal(err)
	}
	if !isNativeWindowsChromiumBinary(winExe) {
		t.Fatalf("expected Windows binary with versioned chrome_elf.dll to pass")
	}

	if err := os.MkdirAll(filepath.Join(winDir, "resources"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(winDir, "resources", "app.asar"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if isNativeWindowsChromiumBinary(winExe) {
		t.Fatalf("expected Windows Electron binary with resources/app.asar to be rejected")
	}
}
