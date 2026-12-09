package llmskit

import (
	"fmt"
	"strings"

	xnethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func hasClassToken(n *xnethtml.Node, want string) bool {
	if n == nil || n.Type != xnethtml.ElementNode {
		return false
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, "class") {
			for _, tok := range strings.Fields(a.Val) {
				if tok == want {
					return true
				}
			}
		}
	}
	return false
}

func getAttr(n *xnethtml.Node, key string) string {
	if n == nil || n.Type != xnethtml.ElementNode {
		return ""
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func findFirstByClass(n *xnethtml.Node, className string) *xnethtml.Node {
	if hasClassToken(n, className) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hit := findFirstByClass(c, className); hit != nil {
			return hit
		}
	}
	return nil
}

func findRevealSlidesContainer(root *xnethtml.Node) *xnethtml.Node {
	reveal := findFirstByClass(root, "reveal")
	if reveal == nil {
		return nil
	}
	return findFirstByClass(reveal, "slides")
}

func renderRevealDeck(doc *xnethtml.Node, slidesRoot *xnethtml.Node, title string) string {
	var out strings.Builder
	out.WriteString("# ")
	out.WriteString(collapseSpace(title))
	out.WriteString("\n")

	sections := renderRevealSlideTree(slidesRoot)
	if len(sections) > 0 {
		out.WriteString("\n")
		out.WriteString(strings.Join(sections, "\n\n"))
		out.WriteString("\n")
	}

	var templates []*xnethtml.Node
	var findTemplates func(*xnethtml.Node)
	findTemplates = func(n *xnethtml.Node) {
		if n.Type == xnethtml.ElementNode && strings.EqualFold(n.Data, "template") && strings.TrimSpace(getAttr(n, "data-slides-lang")) != "" {
			templates = append(templates, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			findTemplates(c)
		}
	}
	findTemplates(doc)

	activeLang := strings.TrimSpace(getAttr(findFirstElement(doc, "html"), "lang"))
	for _, tpl := range templates {
		lang := strings.TrimSpace(getAttr(tpl, "data-slides-lang"))
		if lang == "" || strings.EqualFold(lang, activeLang) {
			continue
		}
		fragHTML := templateInnerHTML(tpl)
		if strings.TrimSpace(fragHTML) == "" {
			continue
		}
		parsed, err := xnethtml.ParseFragment(strings.NewReader(fragHTML), &xnethtml.Node{
			Type:     xnethtml.ElementNode,
			DataAtom: atom.Div,
			Data:     "div",
		})
		if err != nil {
			continue
		}
		wrapper := &xnethtml.Node{Type: xnethtml.ElementNode, DataAtom: atom.Div, Data: "div"}
		for _, node := range parsed {
			wrapper.AppendChild(node)
		}
		locSections := renderRevealSlideTree(wrapper)
		if len(locSections) == 0 {
			continue
		}
		out.WriteString("\n## Locale: ")
		out.WriteString(collapseSpace(lang))
		if locTitle := strings.TrimSpace(getAttr(tpl, "data-slides-title")); locTitle != "" {
			out.WriteString(" — ")
			out.WriteString(collapseSpace(locTitle))
		}
		out.WriteString("\n\n")
		out.WriteString(strings.Join(locSections, "\n\n"))
		out.WriteString("\n")
	}
	return normalizeMarkdown(out.String()) + "\n"
}

func templateInnerHTML(tpl *xnethtml.Node) string {
	var sb strings.Builder
	for c := tpl.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xnethtml.TextNode {
			sb.WriteString(c.Data)
		} else {
			_ = xnethtml.Render(&sb, c)
		}
	}
	return sb.String()
}

func collectLeafSlideSections(container *xnethtml.Node) []*xnethtml.Node {
	var leaves []*xnethtml.Node
	for c := container.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xnethtml.ElementNode || !strings.EqualFold(c.Data, "section") {
			continue
		}
		var nested []*xnethtml.Node
		for sc := c.FirstChild; sc != nil; sc = sc.NextSibling {
			if sc.Type == xnethtml.ElementNode && strings.EqualFold(sc.Data, "section") {
				nested = append(nested, sc)
			}
		}
		if len(nested) > 0 {
			leaves = append(leaves, nested...)
		} else {
			leaves = append(leaves, c)
		}
	}
	return leaves
}

func renderRevealSlideTree(container *xnethtml.Node) []string {
	leaves := collectLeafSlideSections(container)
	var rendered []string
	for i, sec := range leaves {
		var bodyBlocks []string
		var noteBlocks []string
		extractSlideBlocksAndNotes(sec, &bodyBlocks, &noteBlocks)

		body := normalizeMarkdown(strings.Join(bodyBlocks, "\n\n"))
		notes := normalizeMarkdown(strings.Join(noteBlocks, "\n\n"))
		if body == "" && notes == "" {
			continue
		}

		var secBuf strings.Builder
		heading := fmt.Sprintf("## Slide %d", i+1)
		if body != "" {
			firstLine := strings.TrimSpace(strings.SplitN(body, "\n", 2)[0])
			if strings.HasPrefix(firstLine, "# ") || strings.HasPrefix(firstLine, "## ") {
				cleanTitle := strings.TrimSpace(strings.TrimLeft(firstLine, "#"))
				if cleanTitle != "" {
					heading = fmt.Sprintf("## Slide %d: %s", i+1, cleanTitle)
					if idx := strings.IndexByte(body, '\n'); idx >= 0 {
						body = strings.TrimSpace(body[idx+1:])
					} else {
						body = ""
					}
				}
			}
		}
		secBuf.WriteString(heading)
		if body != "" {
			secBuf.WriteString("\n\n")
			secBuf.WriteString(body)
		}
		if notes != "" {
			secBuf.WriteString("\n\nSpeaker notes:\n")
			secBuf.WriteString(notes)
		}
		rendered = append(rendered, secBuf.String())
	}
	return rendered
}

func extractSlideBlocksAndNotes(sec *xnethtml.Node, bodyBlocks *[]string, noteBlocks *[]string) {
	if dn := strings.TrimSpace(getAttr(sec, "data-notes")); dn != "" {
		*noteBlocks = append(*noteBlocks, dn)
	}
	detachNotesAsides(sec, noteBlocks)
	renderBlocks(sec, bodyBlocks, 0)
}

func detachNotesAsides(n *xnethtml.Node, noteBlocks *[]string) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == xnethtml.ElementNode && strings.EqualFold(c.Data, "aside") && hasClassToken(c, "notes") {
			var notes []string
			renderBlocks(c, &notes, 0)
			if joined := normalizeMarkdown(strings.Join(notes, "\n\n")); joined != "" {
				*noteBlocks = append(*noteBlocks, joined)
			}
			n.RemoveChild(c)
		} else {
			detachNotesAsides(c, noteBlocks)
		}
		c = next
	}
}
