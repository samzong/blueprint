package htmlkit

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var inlineImageMIMETypes = map[string]string{
	".svg":  "image/svg+xml",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".avif": "image/avif",
	".ico":  "image/x-icon",
}

func InlineLocalImages(htmlFragment []byte, searchRoots []string) ([]byte, []string, error) {
	if len(htmlFragment) == 0 {
		return nil, nil, nil
	}

	resolvedRoots := make([]string, 0, len(searchRoots))
	for _, root := range searchRoots {
		canonical, err := filepath.EvalSymlinks(root)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, nil, err
		}
		resolvedRoots = append(resolvedRoots, canonical)
	}

	isDoc := looksLikeFullDocument(htmlFragment)
	var nodes []*html.Node
	var docRoot *html.Node
	if isDoc {
		doc, err := html.Parse(bytes.NewReader(htmlFragment))
		if err != nil {
			return nil, nil, err
		}
		docRoot = doc
		nodes = []*html.Node{doc}
	} else {
		contextNode := &html.Node{Type: html.ElementNode, DataAtom: atom.Body, Data: "body"}
		parsed, err := html.ParseFragment(bytes.NewReader(htmlFragment), contextNode)
		if err != nil {
			return nil, nil, err
		}
		nodes = parsed
	}

	referencedSet := make(map[string]struct{})
	dataURICache := make(map[string]string)

	var walk func(n *html.Node) error
	walk = func(n *html.Node) error {
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			for idx := range n.Attr {
				attr := &n.Attr[idx]
				key := strings.ToLower(attr.Key)
				if !isInlineImageAttr(tag, key) {
					continue
				}
				if IsFileURL(attr.Val) {
					return fmt.Errorf("unsafe file:// URL in <%s %s>", tag, attr.Key)
				}
				if !isRelativeLocalAsset(attr.Val) {
					continue
				}
				canonicalPath, dataURI, err := resolveAndEncodeImage(attr.Val, resolvedRoots, searchRoots, dataURICache)
				if err != nil {
					return err
				}
				attr.Val = dataURI
				referencedSet[canonicalPath] = struct{}{}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}

	for _, n := range nodes {
		if err := walk(n); err != nil {
			return nil, nil, err
		}
	}

	var out bytes.Buffer
	if isDoc {
		if err := html.Render(&out, docRoot); err != nil {
			return nil, nil, err
		}
	} else {
		for _, n := range nodes {
			if err := html.Render(&out, n); err != nil {
				return nil, nil, err
			}
		}
	}

	referencedFiles := make([]string, 0, len(referencedSet))
	for p := range referencedSet {
		referencedFiles = append(referencedFiles, p)
	}
	sort.Strings(referencedFiles)
	return out.Bytes(), referencedFiles, nil
}

func looksLikeFullDocument(b []byte) bool {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 {
		return false
	}
	lower := bytes.ToLower(trimmed)
	if bytes.HasPrefix(lower, []byte("<!doctype")) {
		return true
	}
	return bytes.Contains(lower, []byte("<html"))
}

func isInlineImageAttr(tag string, key string) bool {
	if key == "data-background-image" {
		return true
	}
	switch tag {
	case "img":
		return key == "src"
	case "video":
		return key == "poster"
	case "image":
		return key == "href" || key == "xlink:href"
	default:
		return false
	}
}

func resolveAndEncodeImage(rawRef string, resolvedRoots []string, rawRoots []string, cache map[string]string) (string, string, error) {
	if len(resolvedRoots) == 0 {
		if len(rawRoots) == 0 {
			return "", "", fmt.Errorf("%s: no search roots configured", rawRef)
		}
		return "", "", fmt.Errorf("%s: missing local image", rawRef)
	}

	parsed, err := url.Parse(strings.TrimSpace(rawRef))
	if err != nil {
		return "", "", fmt.Errorf("%s: invalid asset reference: %w", rawRef, err)
	}
	relPath := parsed.Path
	if unescaped, err := url.PathUnescape(relPath); err == nil {
		relPath = unescaped
	}
	relPath = strings.TrimLeft(relPath, "/")
	if relPath == "" {
		return "", "", fmt.Errorf("%s: empty asset path", rawRef)
	}
	localRel := filepath.FromSlash(relPath)

	for _, root := range resolvedRoots {
		candidate := filepath.Clean(filepath.Join(root, localRel))
		if !insideDirectory(root, candidate) {
			return "", "", fmt.Errorf("%s: path escapes search root %s", rawRef, root)
		}
		info, lerr := os.Lstat(candidate)
		if lerr != nil {
			if errors.Is(lerr, os.ErrNotExist) {
				continue
			}
			return "", "", lerr
		}
		canonical, rerr := filepath.EvalSymlinks(candidate)
		if rerr != nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return "", "", fmt.Errorf("%s: broken or escaping symlink: %w", rawRef, rerr)
			}
			return "", "", rerr
		}
		if !insideDirectory(root, canonical) {
			return "", "", fmt.Errorf("%s: symlink resolves outside search root %s", rawRef, root)
		}
		if dataURI, ok := cache[canonical]; ok {
			return canonical, dataURI, nil
		}
		ext := strings.ToLower(filepath.Ext(canonical))
		mime, ok := inlineImageMIMETypes[ext]
		if !ok {
			return "", "", fmt.Errorf("%s: unsupported image type %q", rawRef, ext)
		}
		content, err := os.ReadFile(canonical)
		if err != nil {
			return "", "", err
		}
		dataURI := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(content)
		cache[canonical] = dataURI
		return canonical, dataURI, nil
	}

	return "", "", fmt.Errorf("%s: missing local image", rawRef)
}

func insideDirectory(root string, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}
