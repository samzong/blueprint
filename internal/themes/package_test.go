package themes

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samzong/blueprint/internal/workspace"
)

func packageFixture(t *testing.T) []ThemeFile {
	t.Helper()
	return []ThemeFile{{RelativePath: "THEME.md", Content: []byte("# Pitch\nPortable visual rules.\n")}, {RelativePath: "theme.json", Content: []byte(`{"id":"pitch","version":"1.2.3"}`)}, {RelativePath: "assets/theme.css", Content: []byte("@layer theme {body{color:#111;background:#fff}}")}}
}

func writePackageFixture(t *testing.T, files []ThemeFile, mutate func(*zip.FileHeader)) string {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for _, file := range files {
		header := &zip.FileHeader{Name: file.RelativePath, Method: zip.Deflate}
		header.SetMode(0644)
		if mutate != nil {
			mutate(header)
		}
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if header.Mode().IsDir() {
			continue
		}
		if _, err := entry.Write(file.Content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "my theme (1).bptheme")
	if err := os.WriteFile(filename, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return filename
}

func writeSourceFixture(t *testing.T, directory string, files []ThemeFile) {
	t.Helper()
	for _, file := range files {
		name := filepath.Join(directory, filepath.FromSlash(file.RelativePath))
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, file.Content, 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPackageRejectsUnsafeArchives(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	cases := []struct {
		name, path string
		mode       os.FileMode
	}{
		{"traversal", "../escape.css", 0644}, {"absolute", "/escape.css", 0644}, {"backslash", `assets\escape.css`, 0644},
		{"unclean", "assets/../escape.css", 0644}, {"hidden", "assets/.private.css", 0644}, {"directory", "assets/", os.ModeDir | 0755},
		{"symlink", "assets/link.css", os.ModeSymlink | 0777}, {"pipe", "assets/pipe.css", os.ModeNamedPipe | 0644},
		{"script", "scripts/evil.sh", 0644}, {"example", "examples/demo.html", 0644}, {"unknown", "assets/evil.sh", 0644},
		{"duplicate", "THEME.md", 0644}, {"case-collision", "assets/THEME.css", 0644}, {"empty", "", 0644},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := append(packageFixture(t), ThemeFile{RelativePath: tc.path, Content: []byte("bad")})
			filename := writePackageFixture(t, files, func(header *zip.FileHeader) {
				if header.Name == tc.path {
					header.SetMode(tc.mode)
				}
			})
			if _, err := readPackage(filename); err == nil {
				t.Fatal("unsafe archive accepted")
			}
			if _, err := os.Stat(ThemesRootDir()); !os.IsNotExist(err) {
				t.Fatal("rejected archive wrote configuration")
			}
		})
	}
}

func TestPackageLimits(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	for _, tc := range []string{"count", "bytes", "metadata", "forged-size", "archive-size"} {
		t.Run(tc, func(t *testing.T) {
			files := packageFixture(t)
			switch tc {
			case "count":
				for i := 0; i < maxThemeFiles; i++ {
					files = append(files, ThemeFile{RelativePath: fmt.Sprintf("assets/%d.css", i), Content: []byte("body{}")})
				}
			case "bytes", "forged-size":
				files = append(files, ThemeFile{RelativePath: "assets/large.png", Content: bytes.Repeat([]byte{0}, maxThemeBytes+1)})
			case "metadata":
				files[0].Content = bytes.Repeat([]byte("x"), maxMetadataBytes+1)
			}
			filename := writePackageFixture(t, files, nil)
			if tc == "forged-size" {
				data, err := os.ReadFile(filename)
				if err != nil {
					t.Fatal(err)
				}
				for position := 0; position+46 <= len(data); position++ {
					if binary.LittleEndian.Uint32(data[position:]) == 0x02014b50 {
						nameLength := int(binary.LittleEndian.Uint16(data[position+28:]))
						if position+46+nameLength <= len(data) && string(data[position+46:position+46+nameLength]) == "assets/large.png" {
							binary.LittleEndian.PutUint32(data[position+24:], 1)
						}
					}
				}
				if err := os.WriteFile(filename, data, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if tc == "archive-size" {
				if err := os.Truncate(filename, maxThemeBytes+1); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Install(filename, false); err == nil {
				t.Fatal("oversized archive accepted")
			}
		})
	}
}

func TestPackageDeterminismAndInstallation(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	var outputs [][]byte
	for i := 0; i < 2; i++ {
		dir := filepath.Join(t.TempDir(), "my-pitch-repo")
		writeSourceFixture(t, dir, packageFixture(t))
		writeSourceFixture(t, dir, []ThemeFile{{RelativePath: "scripts/evil.sh", Content: []byte("exit 1")}, {RelativePath: "examples/demo.html", Content: []byte("demo")}, {RelativePath: ".DS_Store", Content: []byte("noise")}})
		output := filepath.Join(dir, "pitch.bptheme")
		result, err := Pack(dir, output)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Pack(dir, output); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		outputs = append(outputs, data)
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range archive.File {
			names = append(names, entry.Name)
			if len(entry.Extra) != 0 || entry.Mode().Perm() != 0644 || entry.Modified.Year() != 1980 {
				t.Fatalf("unstable header: %+v", entry.FileHeader)
			}
		}
		if strings.Join(names, ",") != "THEME.md,assets/theme.css,theme.json" {
			t.Fatal(names)
		}
		renamed := filepath.Join(dir, "pitch (1).bptheme")
		if err := os.Rename(output, renamed); err != nil {
			t.Fatal(err)
		}
		installed, err := Install(renamed, i > 0)
		if err != nil {
			t.Fatal(err)
		}
		if installed.ID != "pitch" || installed.Version != "1.2.3" || installed.Directory != filepath.Join(ThemesRootDir(), "pitch") || result.ID != "pitch" {
			t.Fatal(installed)
		}
		if _, err := Install(dir, false); err == nil || !strings.Contains(err.Error(), "--force") {
			t.Fatalf("overwrite accepted: %v", err)
		}
		if _, err := LoadTrustedTheme("pitch"); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(dir, "THEME.md"), time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(outputs[0], outputs[1]) {
		t.Fatal("package bytes differ")
	}
}

func TestPackageSourceAndIdentityBoundaries(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	for _, tc := range []string{"hidden", "extension", "symlink", "css", "missing-id", "fallback"} {
		t.Run(tc, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "pitch")
			files := packageFixture(t)
			switch tc {
			case "hidden":
				files = append(files, ThemeFile{RelativePath: "assets/.private.css", Content: []byte("body{}")})
			case "extension":
				files = append(files, ThemeFile{RelativePath: "assets/evil.sh", Content: []byte("exit 1")})
			case "css":
				files[2].Content = []byte(`body{background:url(https://example.com/image.png)}`)
			case "missing-id", "fallback":
				files[1].Content = []byte(`{"version":"1.2.3"}`)
			}
			writeSourceFixture(t, dir, files)
			if tc == "symlink" {
				if err := os.Symlink("theme.css", filepath.Join(dir, "assets/link.css")); err != nil {
					t.Fatal(err)
				}
			}
			if tc == "missing-id" {
				if _, err := Install(writePackageFixture(t, files, nil), true); err == nil {
					t.Fatal("archive inferred external id")
				}
				return
			}
			output := filepath.Join(t.TempDir(), "pitch.bptheme")
			_, err := Pack(dir, output)
			if tc == "fallback" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := Install(output, true); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("invalid source packed")
			}
			if _, err := Install(dir, true); err == nil {
				t.Fatal("invalid source installed")
			}
		})
	}
}

func TestInstallRollback(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	dir := filepath.Join(t.TempDir(), "pitch")
	writeSourceFixture(t, dir, packageFixture(t))
	if _, err := Install(dir, false); err != nil {
		t.Fatal(err)
	}
	root, err := workspace.OpenSafeRoot(ThemesRootDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := replaceInstallation(root, "missing-staging", "pitch", true); err == nil {
		t.Fatal("missing staging succeeded")
	}
	if _, err := LoadTrustedTheme("pitch"); err != nil {
		t.Fatalf("rollback lost previous Theme: %v", err)
	}
	entries, err := os.ReadDir(ThemesRootDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "pitch" {
		t.Fatal(entries)
	}
}

func TestPackageFilesystemBoundaries(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	source := filepath.Join(t.TempDir(), "my-pitch-repo")
	writeSourceFixture(t, source, packageFixture(t))
	packageFile := writePackageFixture(t, packageFixture(t), nil)
	linked := filepath.Join(t.TempDir(), "linked.bptheme")
	if err := os.Symlink(packageFile, linked); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(linked, false); err == nil {
		t.Fatal("linked archive accepted")
	}
	if _, err := Pack(source, linked); err == nil {
		t.Fatal("linked output accepted")
	}
	if _, err := Install(source, false); err != nil {
		t.Fatal(err)
	}
	if evaluation := EvaluateThemeDirectory(source, "my-pitch-repo"); evaluation.Check.Valid {
		t.Fatal("strict directory identity bypassed")
	}
	lock := filepath.Join(ThemesRootDir(), ".install-lock-pitch")
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(source, true); err == nil {
		t.Fatal("concurrent installer accepted")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(source, true); err != nil {
		t.Fatal(err)
	}
}

func TestPackageRejectsConflictingNamespaces(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	for _, pair := range [][2]string{{"assets/Group/a.png", "assets/group/b.png"}, {"assets/file.png", "assets/file.png/child.png"}} {
		files := append(packageFixture(t), ThemeFile{RelativePath: pair[0], Content: []byte("a")}, ThemeFile{RelativePath: pair[1], Content: []byte("b")})
		if _, err := readPackage(writePackageFixture(t, files, nil)); err == nil {
			t.Fatal("conflicting namespace accepted", pair)
		}
	}
}

func TestInstallationPreservesFilesystemIdentity(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	source := filepath.Join(t.TempDir(), "pitch")
	writeSourceFixture(t, source, packageFixture(t))
	original, err := Install(source, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"ſ.css", "s.css"}, {"é.css", "é.css"}, {"ſ/a.png", "s/b.png"}} {
		t.Run(pair[0], func(t *testing.T) {
			probe := t.TempDir()
			first := strings.Split(pair[0], "/")[0]
			second := strings.Split(pair[1], "/")[0]
			if err := os.WriteFile(filepath.Join(probe, first), []byte("a"), 0644); err != nil {
				t.Fatal(err)
			}
			_, aliasErr := os.Stat(filepath.Join(probe, second))
			aliases := aliasErr == nil
			files := append(packageFixture(t), ThemeFile{RelativePath: "assets/" + pair[0], Content: []byte("a")}, ThemeFile{RelativePath: "assets/" + pair[1], Content: []byte("b")})
			result, err := Install(writePackageFixture(t, files, nil), true)
			if aliases {
				if err == nil {
					t.Fatal("filesystem alias silently changed installed content")
				}
				saved, err := LoadTrustedTheme("pitch")
				if err != nil || saved.SHA256 != original.SHA256 {
					t.Fatal("rejected alias changed previous installation", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				saved, err := LoadTrustedTheme("pitch")
				if err != nil || saved.SHA256 != result.SHA256 {
					t.Fatal("installed identity changed", err)
				}
				if _, err := Install(source, true); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
