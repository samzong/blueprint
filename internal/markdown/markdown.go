package markdown

import (
	"bytes"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

var mermaidCodeBlockPattern = regexp.MustCompile(`(?s)<pre><code class="language-mermaid">(.*?)</code></pre>`)

type Heading struct {
	Level int    `json:"level"`
	ID    string `json:"id"`
	Text  string `json:"text"`
}

type ArchiveDocument struct {
	Path     string    `json:"path"`
	Title    string    `json:"title"`
	Content  string    `json:"content"`
	HTML     string    `json:"html"`
	Headings []Heading `json:"headings,omitempty"`
	Snippet  string    `json:"snippet,omitempty"`
}

var markdownEngine = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
)

func compileMarkdownDocument(docPath string, rawContent string, knownDocs map[string]struct{}) (ArchiveDocument, error) {
	body := stripBOMAndFrontmatter(rawContent)
	source := []byte(body)

	ctx := parser.NewContext()
	root := markdownEngine.Parser().Parse(text.NewReader(source), parser.WithContext(ctx))

	var headings []Heading
	var firstH1 string
	var snippetParts []string
	var linkErr error

	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}

		switch n := node.(type) {
		case *ast.Heading:
			headingText := strings.TrimSpace(extractNodeText(n, source))
			id := ""
			if rawID, ok := n.AttributeString("id"); ok {
				if b, ok := rawID.([]byte); ok {
					id = string(b)
				} else if s, ok := rawID.(string); ok {
					id = s
				}
			}
			if headingText != "" {
				headings = append(headings, Heading{
					Level: n.Level,
					ID:    id,
					Text:  headingText,
				})
				if n.Level == 1 && firstH1 == "" {
					firstH1 = headingText
				}
			}
		case *ast.Link:
			dest := string(n.Destination)
			if err := validateDocumentLink(docPath, dest, knownDocs); err != nil {
				linkErr = err
				return ast.WalkStop, nil
			}
			if rewritten := rewriteInternalDocLink(docPath, dest, knownDocs); rewritten != "" {
				n.Destination = []byte(rewritten)
			}
		case *ast.Paragraph:
			if len(snippetParts) < 6 {
				pText := collapseWhitespace(extractNodeText(n, source))
				if pText != "" {
					snippetParts = append(snippetParts, pText)
				}
			}
		}

		return ast.WalkContinue, nil
	})

	if linkErr != nil {
		return ArchiveDocument{}, linkErr
	}

	var rendered bytes.Buffer
	if err := markdownEngine.Renderer().Render(&rendered, source, root); err != nil {
		return ArchiveDocument{}, fmt.Errorf("%s: render markdown: %w", docPath, err)
	}
	renderedHTML := mermaidCodeBlockPattern.ReplaceAllString(rendered.String(), `<pre class="mermaid">$1</pre>`)

	title := firstH1
	if title == "" {
		title = fallbackTitleFromPath(docPath)
	}

	snippet := truncateRunes(strings.Join(snippetParts, " "), 240)

	return ArchiveDocument{
		Path:     docPath,
		Title:    title,
		Content:  rawContent,
		HTML:     renderedHTML,
		Headings: headings,
		Snippet:  snippet,
	}, nil
}

func resolveKnownDocPath(docPath, rawTarget string, knownDocs map[string]struct{}) (string, string, bool) {
	target := strings.TrimSpace(rawTarget)
	if unescaped, err := url.PathUnescape(target); err == nil {
		target = unescaped
	}
	if strings.HasPrefix(target, "/") {
		resolved := path.Clean(strings.TrimLeft(target, "/"))
		if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") {
			return resolved, "broken", false
		}
		if _, ok := knownDocs[resolved]; ok {
			return resolved, "", true
		}
		return resolved, "broken", false
	}
	baseDir := path.Dir(docPath)
	joined := target
	if baseDir != "." {
		joined = baseDir + "/" + target
	}
	resolved := path.Clean(joined)
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") {
		return resolved, "escape", false
	}
	if _, ok := knownDocs[resolved]; ok {
		return resolved, "", true
	}
	if !strings.HasPrefix(target, "./") && !strings.HasPrefix(target, "../") {
		rootCandidate := path.Clean(target)
		if _, ok := knownDocs[rootCandidate]; ok {
			return rootCandidate, "", true
		}
	}
	return resolved, "broken", false
}

func rewriteInternalDocLink(docPath, dest string, knownDocs map[string]struct{}) string {
	trimmed := strings.TrimSpace(dest)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "?") || strings.HasPrefix(trimmed, "//") {
		return ""
	}
	if hasURLScheme(trimmed) {
		return ""
	}
	target := trimmed
	fragment := ""
	if hashIdx := strings.IndexByte(target, '#'); hashIdx >= 0 {
		fragment = target[hashIdx+1:]
		target = target[:hashIdx]
	}
	if qIdx := strings.IndexByte(target, '?'); qIdx >= 0 {
		target = target[:qIdx]
	}
	if strings.TrimSpace(target) == "" {
		return ""
	}
	resolved, _, ok := resolveKnownDocPath(docPath, target, knownDocs)
	if !ok {
		return ""
	}
	slug := strings.TrimSuffix(resolved, ".md")
	slug = strings.TrimSuffix(slug, ".markdown")
	parts := strings.Split(slug, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	out := "#/" + strings.Join(parts, "/")
	if fragment != "" {
		out += "#" + url.PathEscape(fragment)
	}
	return out
}

func stripBOMAndFrontmatter(raw string) string {
	s := strings.TrimPrefix(raw, "\uFEFF")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return s
	}
	rest := s[4:]
	if strings.HasPrefix(rest, "---\n") {
		return rest[4:]
	}
	if rest == "---" {
		return ""
	}
	if idx := strings.Index(rest, "\n---\n"); idx >= 0 {
		return rest[idx+5:]
	}
	if strings.HasSuffix(rest, "\n---") {
		return ""
	}
	return s
}

func extractNodeText(node ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(node, func(child ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch c := child.(type) {
		case *ast.Text:
			b.Write(c.Segment.Value(source))
			if c.SoftLineBreak() || c.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(c.Value)
		case *ast.CodeSpan:
			for sub := c.FirstChild(); sub != nil; sub = sub.NextSibling() {
				if t, ok := sub.(*ast.Text); ok {
					b.Write(t.Segment.Value(source))
				}
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

func validateDocumentLink(docPath string, rawDest string, knownDocs map[string]struct{}) error {
	dest := strings.TrimSpace(rawDest)
	if dest == "" || strings.HasPrefix(dest, "#") || strings.HasPrefix(dest, "?") {
		return nil
	}

	lower := strings.ToLower(stripControlSpaces(dest))
	if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "vbscript:") || strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, "data:") {
		return fmt.Errorf("%s: unsafe link destination %q", docPath, rawDest)
	}

	if hasURLScheme(dest) || strings.HasPrefix(dest, "//") {
		return nil
	}

	target := dest
	if idx := strings.IndexAny(target, "#?"); idx >= 0 {
		target = target[:idx]
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return nil
	}

	if unescaped, err := url.PathUnescape(target); err == nil {
		if !strings.HasSuffix(strings.ToLower(unescaped), ".md") {
			return nil
		}
	} else if !strings.HasSuffix(strings.ToLower(target), ".md") {
		return nil
	}

	resolved, reason, ok := resolveKnownDocPath(docPath, target, knownDocs)
	if ok {
		return nil
	}
	if reason == "escape" {
		return fmt.Errorf("%s: relative markdown link %q escapes archive root", docPath, rawDest)
	}
	return fmt.Errorf("%s: broken relative markdown link %q (resolved to %q)", docPath, rawDest, resolved)
}

func stripControlSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] > 0x20 {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func hasURLScheme(s string) bool {
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return false
	}
	for i := 0; i < colon; i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && (c < '0' || c > '9') && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

func fallbackTitleFromPath(docPath string) string {
	base := path.Base(docPath)
	base = strings.TrimSuffix(base, path.Ext(base))
	i := 0
	for i < len(base) && base[i] >= '0' && base[i] <= '9' {
		i++
	}
	if i > 0 && i < len(base) && base[i] == '-' {
		base = base[i+1:]
	}
	base = strings.ReplaceAll(base, "-", " ")
	var out strings.Builder
	wordStart := true
	for _, r := range base {
		if unicode.IsSpace(r) {
			out.WriteRune(r)
			wordStart = true
			continue
		}
		if wordStart {
			out.WriteRune(unicode.ToTitle(r))
			wordStart = false
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String()) + "..."
}
