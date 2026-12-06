package shell

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/workspace"
	"golang.org/x/net/html"
)

func Validate(content []byte, id string) error {
	if err := htmlkit.CheckDocumentBasics(id, content); err != nil {
		return err
	}
	if _, err := htmlkit.CheckExternalHTML(id, content, false); err != nil {
		return err
	}
	z := html.NewTokenizer(bytes.NewReader(content))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt == html.StartTagToken {
			t := z.Token()
			if t.Data == "style" {
				if z.Next() == html.TextToken && !PortableCSS(z.Text()) {
					return fmt.Errorf("%s: non-portable CSS", id)
				}
			}
		}
	}
	return nil
}

func Check(ctx catalog.CheckContext, id string) error {
	content := ctx.HTML
	if len(content) == 0 {
		entry := ctx.EntryPath
		if entry == "" {
			entry = filepath.Join(ctx.ProjectRoot, "index.html")
		} else if !filepath.IsAbs(entry) {
			entry = filepath.Join(ctx.ProjectRoot, entry)
		}
		data, err := os.ReadFile(entry)
		if err != nil {
			return err
		}
		content = data
	}
	z := html.NewTokenizer(bytes.NewReader(content))
	var dependencies []string
	found := false
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt == html.StartTagToken {
			t := z.Token()
			if t.Data != "html" {
				continue
			}
			for _, a := range t.Attr {
				if a.Key == "data-blueprint-dependencies" {
					if err := json.Unmarshal([]byte(a.Val), &dependencies); err != nil {
						return err
					}
					found = true
				}
			}
			break
		}
	}
	if !found {
		return fmt.Errorf("%s: missing build metadata; rebuild the Artifact", id)
	}
	for _, name := range dependencies {
		if !filepath.IsLocal(filepath.FromSlash(name)) || strings.HasPrefix(name, ".git/") {
			return fmt.Errorf("%s: invalid source dependency", id)
		}
	}
	root, err := workspace.OpenSafeRoot(ctx.ProjectRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := SourceFiles(root, dependencies)
	if err != nil {
		return err
	}
	hash, err := htmlkit.ComputeSourceHash(ctx.ProjectRoot, files)
	if err != nil {
		return err
	}
	if !htmlkit.VerifyFastCheck(content, id, hash) {
		return fmt.Errorf("%s: sources changed or output was modified; rebuild the Artifact", id)
	}
	return nil
}
