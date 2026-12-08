package delivery

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeriveAndValidateWorkerName(t *testing.T) {
	if err := ValidateWorkerName("my-deck-01"); err != nil {
		t.Fatalf("expected valid name, got %v", err)
	}
	if err := ValidateWorkerName("-bad"); err == nil {
		t.Fatal("expected leading hyphen to fail")
	}
	if err := ValidateWorkerName("BadName"); err == nil {
		t.Fatal("expected uppercase name to fail")
	}
	if err := ValidateWorkerName(strings.Repeat("a", MaxWorkerNameLength+1)); err == nil {
		t.Fatal("expected overlong name to fail")
	}

	derived, err := DeriveWorkerName("My Cool Pitch_Deck 2026!")
	if err != nil {
		t.Fatalf("DeriveWorkerName failed: %v", err)
	}
	if derived != "my-cool-pitch-deck-2026" {
		t.Fatalf("unexpected derived name: %q", derived)
	}

	longName, err := DeriveWorkerName(strings.Repeat("segment-", 12))
	if err != nil {
		t.Fatalf("DeriveWorkerName long failed: %v", err)
	}
	if len(longName) > MaxWorkerNameLength {
		t.Fatalf("expected derived name <= %d, got %d (%q)", MaxWorkerNameLength, len(longName), longName)
	}
	if err := ValidateWorkerName(longName); err != nil {
		t.Fatalf("derived long name invalid: %v", err)
	}

	nonASCII, err := DeriveWorkerName("Caf\u00e9 Dossier")
	if err != nil {
		t.Fatalf("DeriveWorkerName non-ASCII failed: %v", err)
	}
	if !strings.HasPrefix(nonASCII, "caf-dossier-") {
		t.Fatalf("expected hashed suffix for non-ASCII name, got %q", nonASCII)
	}
	if err := ValidateWorkerName(nonASCII); err != nil {
		t.Fatalf("derived non-ASCII name invalid: %v", err)
	}
}

func TestStageDirectoryHashAndRejections(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	outside := t.TempDir()

	htmlBytes := []byte("<html><body>hello</body></html>")
	if err := os.WriteFile(filepath.Join(src, "index.html"), htmlBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	jsBytes := []byte("export default 1;")
	if err := os.WriteFile(filepath.Join(src, "assets", "app.js"), jsBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".env"), []byte("SECRET=x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".git", "config"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "node_modules", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "node_modules", "x", "index.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	entries, err := StageDirectory(src, dst)
	if err != nil {
		t.Fatalf("StageDirectory failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 staged assets, got %d: %+v", len(entries), entries)
	}

	if entries[0].URLPath != "/assets/app.js" || entries[1].URLPath != "/index.html" {
		t.Fatalf("unexpected staged URL paths: %+v", entries)
	}

	wantSum := sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(htmlBytes) + "html"))
	wantHash := hex.EncodeToString(wantSum[:])[:32]
	if entries[1].Hash != wantHash {
		t.Fatalf("hash mismatch: got %s want %s", entries[1].Hash, wantHash)
	}
	if entries[1].Size != int64(len(htmlBytes)) {
		t.Fatalf("size mismatch: got %d want %d", entries[1].Size, len(htmlBytes))
	}

	symSrc := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "leak.txt"), []byte("leak"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "leak.txt"), filepath.Join(symSrc, "leak.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := StageDirectory(symSrc, t.TempDir()); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}

	bigSrc := t.TempDir()
	bigFile := filepath.Join(bigSrc, "huge.bin")
	f, err := os.Create(bigFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxStaticAssetBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if _, err := StageDirectory(bigSrc, t.TempDir()); err == nil || !strings.Contains(err.Error(), "25 MiB") {
		t.Fatalf("expected > 25 MiB rejection, got %v", err)
	}
}

func TestStageSingleFileAndAssetsIgnore(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "deck.html")
	if err := os.WriteFile(entry, []byte("<html>deck</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "llms.txt"), []byte("summary"), 0o644); err != nil {
		t.Fatal(err)
	}

	dst := t.TempDir()
	assets, err := StageSingleFile(entry, dst, true)
	if err != nil {
		t.Fatalf("StageSingleFile failed: %v", err)
	}
	if len(assets) != 2 || assets[0].URLPath != "/index.html" || assets[1].URLPath != "/llms.txt" {
		t.Fatalf("unexpected staged single-file assets: %+v", assets)
	}

	site := t.TempDir()
	writeFile := func(rel, body string) {
		t.Helper()
		full := filepath.Join(site, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("index.html", "<!doctype html><script src=\"assets/app.js\"></script>")
	writeFile("assets/app.js", "console.log(1);")
	writeFile("assets/draft.tmp", "skip")
	writeFile("notes/private.md", "secret")
	writeFile("notes/public.md", "keep")
	writeFile("private/hidden.txt", "skip")
	writeFile("src/slides.json", "{}")
	writeFile(".blueprint.json", "{}")
	writeFile(".blueprint/theme/STYLE.md", "style")
	writeFile(".assetsignore", "*.tmp\nprivate/\nnotes/*\n!notes/public.md\n")

	staged, err := StageDirectoryWithOptions(site, t.TempDir(), StageDirectoryOptions{
		SkipTopLevel: map[string]bool{"src": true},
	})
	if err != nil {
		t.Fatalf("StageDirectoryWithOptions failed: %v", err)
	}
	var urls []string
	for _, a := range staged {
		urls = append(urls, a.URLPath)
	}
	want := []string{"/assets/app.js", "/index.html", "/notes/public.md"}
	if strings.Join(urls, ",") != strings.Join(want, ",") {
		t.Fatalf("staged URLs = %v, want %v", urls, want)
	}
}

func TestGenerateBasicAuthCredentials(t *testing.T) {
	c1, err := GenerateBasicAuthCredentials()
	if err != nil {
		t.Fatal(err)
	}
	c2, err := GenerateBasicAuthCredentials()
	if err != nil {
		t.Fatal(err)
	}
	if c1.Username != "viewer" || len(c1.Password) != 32 || c1.Password == c2.Password {
		t.Fatalf("unexpected credentials: %+v %+v", c1, c2)
	}
}
