package llmskit

import (
	"bytes"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	xnethtml "golang.org/x/net/html"
)

var (
	fileURLPattern      = regexp.MustCompile(`(?i)\bfile://`)
	projectTokenPattern = regexp.MustCompile(`__PROJECT_[A-Z0-9_]+__`)
	braceTokenPattern   = regexp.MustCompile(`\{\{[A-Za-z0-9_.-]+\}\}`)
	dataURIPattern      = regexp.MustCompile(`(?i)^\s*data:`)
	multiSpacePattern   = regexp.MustCompile(`[ \t\r\n]+`)
	multiNewlinePattern = regexp.MustCompile(`\n{3,}`)
)

func ValidateCompanion(name string, data []byte) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("%s: must be valid UTF-8", name)
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return fmt.Errorf("%s: must not be empty", name)
	}
	var fenceChar byte
	fenceLen := 0
	for _, line := range strings.Split(trimmed, "\n") {
		s := strings.TrimSpace(line)
		if ch, n := parseFence(s); n >= 3 {
			if fenceLen == 0 {
				fenceChar, fenceLen = ch, n
				continue
			}
			if ch == fenceChar && n >= fenceLen && strings.TrimSpace(s[n:]) == "" {
				fenceChar, fenceLen = 0, 0
				continue
			}
		}
		if fenceLen > 0 {
			continue
		}
		outsideCode := stripInlineCodeSpans(line)
		if fileURLPattern.MatchString(outsideCode) {
			return fmt.Errorf("%s: contains file:// URL", name)
		}
		if projectTokenPattern.MatchString(outsideCode) || braceTokenPattern.MatchString(outsideCode) {
			return fmt.Errorf("%s: contains unresolved template placeholder", name)
		}
	}
	return nil
}

func parseFence(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0
	}
	return ch, n
}

func stripInlineCodeSpans(line string) string {
	var out strings.Builder
	out.Grow(len(line))
	i := 0
	for i < len(line) {
		if line[i] != '`' {
			out.WriteByte(line[i])
			i++
			continue
		}
		start := i
		for i < len(line) && line[i] == '`' {
			i++
		}
		ticks := i - start
		closeIdx := findMatchingBackticks(line, i, ticks)
		if closeIdx < 0 {
			out.WriteString(line[start:i])
			continue
		}
		out.WriteByte(' ')
		i = closeIdx + ticks
	}
	return out.String()
}

func findMatchingBackticks(s string, from, count int) int {
	for i := from; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		start := i
		for i < len(s) && s[i] == '`' {
			i++
		}
		if i-start == count {
			return start
		}
	}
	return -1
}

func AlternateMarkdownHrefs(htmlBytes []byte) []string {
	doc, err := xnethtml.Parse(bytes.NewReader(htmlBytes))
	if err != nil {
		return nil
	}
	var hrefs []string
	var walk func(*xnethtml.Node, bool)
	walk = func(n *xnethtml.Node, inHead bool) {
		if n.Type == xnethtml.ElementNode {
			tag := strings.ToLower(n.Data)
			if tag == "head" {
				inHead = true
			} else if tag == "body" {
				inHead = false
			}
			if inHead && tag == "link" {
				var rel, typ, href string
				for _, a := range n.Attr {
					switch strings.ToLower(a.Key) {
					case "rel":
						rel = a.Val
					case "type":
						typ = a.Val
					case "href":
						href = strings.TrimSpace(a.Val)
					}
				}
				if hasRelToken(rel, "alternate") && isMarkdownMediaType(typ) && href != "" {
					hrefs = append(hrefs, href)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, inHead)
		}
	}
	walk(doc, false)
	return hrefs
}

func ResolveLocalCompanionPath(raw string) (string, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", false, nil
	}
	if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, `\\`) {
		return "", false, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false, err
	}
	if parsed.Scheme != "" || parsed.Host != "" {
		if strings.EqualFold(parsed.Scheme, "file") {
			return "", false, fmt.Errorf("file:// URLs are not allowed")
		}
		return "", false, nil
	}
	cleaned := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(parsed.Path, "\\", "/")), "/")
	if cleaned == "" || cleaned == "." || strings.HasPrefix(parsed.Path, "/") {
		return "", false, fmt.Errorf("must be a relative path inside the project")
	}
	for _, seg := range strings.Split(strings.ReplaceAll(parsed.Path, "\\", "/"), "/") {
		if seg == ".." {
			return "", false, fmt.Errorf("must stay inside the project")
		}
		if strings.HasPrefix(seg, ".") && seg != "." {
			return "", false, fmt.Errorf("hidden paths are excluded from publication")
		}
		if strings.EqualFold(seg, "node_modules") {
			return "", false, fmt.Errorf("node_modules paths are excluded from publication")
		}
	}
	if !filepath.IsLocal(filepath.FromSlash(cleaned)) {
		return "", false, fmt.Errorf("must stay inside the project")
	}
	return cleaned, true, nil
}

func hasRelToken(rel, want string) bool {
	for _, field := range strings.Fields(strings.ToLower(rel)) {
		if field == want {
			return true
		}
	}
	return false
}

func isMarkdownMediaType(raw string) bool {
	media := strings.ToLower(strings.TrimSpace(raw))
	if semi := strings.IndexByte(media, ';'); semi >= 0 {
		media = strings.TrimSpace(media[:semi])
	}
	return media == "text/markdown"
}

func FromHTML(titleFallback string, htmlBytes []byte) (string, error) {
	if !utf8.Valid(htmlBytes) {
		return "", fmt.Errorf("html must be valid UTF-8")
	}
	doc, err := xnethtml.Parse(bytes.NewReader(htmlBytes))
	if err != nil {
		return "", err
	}
	title := strings.TrimSpace(extractTitle(doc))
	if title == "" {
		title = strings.TrimSpace(titleFallback)
	}
	if title == "" {
		title = "Document"
	}

	root := findFirstElement(doc, "body")
	if root == nil {
		root = doc
	}
	if slidesRoot := findRevealSlidesContainer(root); slidesRoot != nil {
		return renderRevealDeck(doc, slidesRoot, title), nil
	}

	var blocks []string
	renderBlocks(root, &blocks, 0)
	body := normalizeMarkdown(strings.Join(blocks, "\n\n"))

	var out strings.Builder
	out.WriteString("# ")
	out.WriteString(collapseSpace(title))
	out.WriteString("\n")
	if body != "" {
		trimmedFirst := strings.TrimSpace(strings.SplitN(body, "\n", 2)[0])
		if strings.EqualFold(trimmedFirst, "# "+collapseSpace(title)) {
			if idx := strings.IndexByte(body, '\n'); idx >= 0 {
				body = strings.TrimSpace(body[idx+1:])
			} else {
				body = ""
			}
		}
	}
	if body != "" {
		out.WriteString("\n")
		out.WriteString(body)
		out.WriteString("\n")
	}
	return out.String(), nil
}

func extractTitle(doc *xnethtml.Node) string {
	n := findFirstElement(doc, "title")
	if n == nil {
		return ""
	}
	return collapseSpace(nodeText(n))
}

func findFirstElement(n *xnethtml.Node, tag string) *xnethtml.Node {
	if n.Type == xnethtml.ElementNode && strings.EqualFold(n.Data, tag) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hit := findFirstElement(c, tag); hit != nil {
			return hit
		}
	}
	return nil
}

func shouldSkipNode(n *xnethtml.Node) bool {
	if n.Type != xnethtml.ElementNode {
		return false
	}
	switch strings.ToLower(n.Data) {
	case "script", "style", "noscript", "template", "head":
		return true
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, "data-blueprint-preview-ui") || strings.EqualFold(a.Key, "hidden") {
			return true
		}
	}
	return false
}

func isBlockTag(tag string) bool {
	switch tag {
	case "address", "article", "aside", "blockquote", "dd", "details", "dialog", "div", "dl", "dt",
		"fieldset", "figcaption", "figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6",
		"header", "hr", "li", "main", "nav", "ol", "p", "pre", "section", "summary", "svg", "table", "ul":
		return true
	}
	return false
}

func renderBlocks(n *xnethtml.Node, out *[]string, listDepth int) {
	if shouldSkipNode(n) {
		return
	}
	if n.Type == xnethtml.ElementNode {
		tag := strings.ToLower(n.Data)
		switch tag {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			txt := collapseSpace(renderInline(n))
			if txt != "" {
				level := int(tag[1] - '0')
				*out = append(*out, strings.Repeat("#", level)+" "+txt)
			}
			return
		case "p":
			txt := collapseSpace(renderInline(n))
			if txt != "" {
				*out = append(*out, txt)
			}
			return
		case "pre":
			code := strings.TrimRight(nodeText(n), "\r\n")
			if strings.TrimSpace(code) != "" {
				*out = append(*out, "```\n"+code+"\n```")
			}
			return
		case "blockquote":
			var inner []string
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				renderBlocks(c, &inner, listDepth)
			}
			txt := strings.TrimSpace(strings.Join(inner, "\n"))
			if txt == "" {
				txt = collapseSpace(renderInline(n))
			}
			if txt != "" {
				lines := strings.Split(txt, "\n")
				for i, line := range lines {
					lines[i] = "> " + line
				}
				*out = append(*out, strings.Join(lines, "\n"))
			}
			return
		case "ul", "ol":
			rendered := renderList(n, tag == "ol", listDepth)
			if rendered != "" {
				*out = append(*out, rendered)
			}
			return
		case "table":
			rendered := renderTable(n)
			if rendered != "" {
				*out = append(*out, rendered)
			}
			return
		case "svg":
			rendered := renderInlineSVG(n)
			if rendered != "" {
				*out = append(*out, rendered)
			}
			return
		}
	}
	var inlineBuf strings.Builder
	flushInline := func() {
		txt := collapseSpace(inlineBuf.String())
		inlineBuf.Reset()
		if txt != "" {
			*out = append(*out, txt)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if shouldSkipNode(c) {
			continue
		}
		if c.Type == xnethtml.ElementNode && isBlockTag(strings.ToLower(c.Data)) {
			flushInline()
			renderBlocks(c, out, listDepth)
			continue
		}
		if c.Type == xnethtml.TextNode || c.Type == xnethtml.ElementNode {
			inlineBuf.WriteString(renderInline(c))
		}
	}
	flushInline()
}

func renderList(n *xnethtml.Node, ordered bool, depth int) string {
	var lines []string
	indent := strings.Repeat("  ", depth)
	index := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xnethtml.ElementNode || !strings.EqualFold(c.Data, "li") {
			continue
		}
		index++
		prefix := "- "
		if ordered {
			prefix = fmt.Sprintf("%d. ", index)
		}
		var itemInline strings.Builder
		var nested []string
		for ch := c.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type == xnethtml.ElementNode && (strings.EqualFold(ch.Data, "ul") || strings.EqualFold(ch.Data, "ol")) {
				if sub := renderList(ch, strings.EqualFold(ch.Data, "ol"), depth+1); sub != "" {
					nested = append(nested, sub)
				}
				continue
			}
			itemInline.WriteString(renderInline(ch))
		}
		txt := collapseSpace(itemInline.String())
		if txt != "" {
			lines = append(lines, indent+prefix+txt)
		}
		lines = append(lines, nested...)
	}
	return strings.Join(lines, "\n")
}

func renderTable(table *xnethtml.Node) string {
	var rows [][]string
	var collect func(*xnethtml.Node)
	collect = func(n *xnethtml.Node) {
		if shouldSkipNode(n) {
			return
		}
		if n.Type == xnethtml.ElementNode && strings.EqualFold(n.Data, "tr") {
			var row []string
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == xnethtml.ElementNode && (strings.EqualFold(c.Data, "th") || strings.EqualFold(c.Data, "td")) {
					cell := strings.ReplaceAll(collapseSpace(renderInline(c)), "|", `\|`)
					row = append(row, cell)
				}
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(table)
	if len(rows) == 0 {
		return ""
	}
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	formatRow := func(r []string) string {
		padded := make([]string, cols)
		copy(padded, r)
		return "| " + strings.Join(padded, " | ") + " |"
	}
	sep := make([]string, cols)
	for i := range sep {
		sep[i] = "---"
	}
	lines := []string{formatRow(rows[0]), "| " + strings.Join(sep, " | ") + " |"}
	for _, r := range rows[1:] {
		lines = append(lines, formatRow(r))
	}
	return strings.Join(lines, "\n")
}

func renderInlineSVG(n *xnethtml.Node) string {
	var parts []string
	var walk func(*xnethtml.Node)
	walk = func(cur *xnethtml.Node) {
		if cur.Type == xnethtml.ElementNode {
			tag := strings.ToLower(cur.Data)
			if tag == "defs" || tag == "style" || tag == "script" {
				return
			}
			if tag == "title" || tag == "desc" || tag == "text" {
				txt := collapseSpace(nodeText(cur))
				if txt != "" {
					parts = append(parts, txt)
				}
				return
			}
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	if len(parts) == 0 {
		return ""
	}
	return "> Diagram: " + strings.Join(dedupeStrings(parts), " · ")
}

func renderInline(n *xnethtml.Node) string {
	if shouldSkipNode(n) {
		return ""
	}
	if n.Type == xnethtml.TextNode {
		return n.Data
	}
	if n.Type != xnethtml.ElementNode {
		var sb strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			sb.WriteString(renderInline(c))
		}
		return sb.String()
	}
	tag := strings.ToLower(n.Data)
	switch tag {
	case "br":
		return " "
	case "img":
		alt := collapseSpace(attrVal(n, "alt"))
		if alt == "" {
			return ""
		}
		return "[" + alt + "]"
	case "code":
		txt := collapseSpace(nodeText(n))
		if txt == "" {
			return ""
		}
		return "`" + txt + "`"
	case "a":
		href := strings.TrimSpace(attrVal(n, "href"))
		var sb strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			sb.WriteString(renderInline(c))
		}
		label := collapseSpace(sb.String())
		if href == "" || dataURIPattern.MatchString(href) || strings.HasPrefix(strings.ToLower(href), "javascript:") || fileURLPattern.MatchString(href) {
			return label
		}
		if label == "" {
			return href
		}
		return "[" + label + "](" + href + ")"
	}
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		sb.WriteString(renderInline(c))
	}
	return sb.String()
}

func attrVal(n *xnethtml.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func nodeText(n *xnethtml.Node) string {
	var sb strings.Builder
	var walk func(*xnethtml.Node)
	walk = func(cur *xnethtml.Node) {
		if cur.Type == xnethtml.TextNode {
			sb.WriteString(cur.Data)
			return
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return sb.String()
}

func collapseSpace(s string) string {
	return strings.TrimSpace(multiSpacePattern.ReplaceAllString(s, " "))
}

func normalizeMarkdown(s string) string {
	return strings.TrimSpace(multiNewlinePattern.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n"))
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}
