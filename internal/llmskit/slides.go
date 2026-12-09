package llmskit

import (
	"fmt"
	"strings"

	xnethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type SlidesLocale struct {
	Lang  string
	Label string
	Title string
	HTML  string
}

type SlidesDeck struct {
	Title        string
	Lang         string
	Date         string
	Footer       string
	BrandLabel   string
	BrandTagline string
	BrandURL     string
	Locales      []SlidesLocale
}

type parsedSlide struct {
	Heading string
	Summary string
	Body    string
	Notes   string
}

func FromSlides(deck SlidesDeck) (string, string, error) {
	title := strings.TrimSpace(deck.Title)
	if title == "" {
		title = "Presentation"
	}
	locales := deck.Locales
	if len(locales) == 0 {
		return "", "", fmt.Errorf("slides deck requires at least one locale")
	}

	primaryIdx := 0
	for i, loc := range locales {
		if loc.Lang == deck.Lang {
			primaryIdx = i
			break
		}
	}

	localeSlides := make([][]parsedSlide, len(locales))
	for i, loc := range locales {
		slides, err := parseSlideSections(loc.HTML)
		if err != nil {
			return "", "", err
		}
		localeSlides[i] = slides
	}

	primary := localeSlides[primaryIdx]

	var meta []string
	meta = append(meta, fmt.Sprintf("> %d slides", len(primary)))
	if deck.Lang != "" {
		meta = append(meta, "> Language: "+deck.Lang)
	}
	if deck.Date != "" {
		meta = append(meta, "> Date: "+deck.Date)
	}
	if deck.BrandLabel != "" {
		brand := deck.BrandLabel
		if deck.BrandTagline != "" {
			brand += " — " + deck.BrandTagline
		}
		meta = append(meta, "> Brand: "+brand)
	}
	if deck.Footer != "" {
		meta = append(meta, "> Footer: "+deck.Footer)
	}
	if len(locales) > 1 {
		var langs []string
		for _, loc := range locales {
			langs = append(langs, loc.Lang)
		}
		meta = append(meta, "> Locales: "+strings.Join(langs, ", "))
	}

	var idx strings.Builder
	idx.WriteString("# ")
	idx.WriteString(collapseSpace(title))
	idx.WriteString("\n\n")
	idx.WriteString(strings.Join(meta, "\n"))
	idx.WriteString("\n\n## Slides\n\n")
	for i, s := range primary {
		heading := s.Heading
		if heading == "" {
			heading = fmt.Sprintf("Slide %d", i+1)
		}
		line := fmt.Sprintf("%d. %s", i+1, heading)
		if s.Summary != "" {
			line += " — " + s.Summary
		}
		idx.WriteString(line + "\n")
	}
	idx.WriteString("\n## Companions\n\n")
	idx.WriteString("- Full slide deck and speaker notes: `llms-full.txt`\n")

	var full strings.Builder
	full.WriteString("# ")
	full.WriteString(collapseSpace(title))
	full.WriteString("\n\n")
	full.WriteString(strings.Join(meta, "\n"))
	full.WriteString("\n")

	writeLocaleSlides := func(slides []parsedSlide, prefix string) {
		for i, s := range slides {
			heading := s.Heading
			if heading == "" {
				heading = fmt.Sprintf("Slide %d", i+1)
			}
			full.WriteString(fmt.Sprintf("\n%s Slide %d: %s\n", prefix, i+1, heading))
			if s.Body != "" {
				full.WriteString("\n" + s.Body + "\n")
			}
			if s.Notes != "" {
				full.WriteString("\n" + prefix + "# Speaker Notes\n\n" + s.Notes + "\n")
			}
		}
	}

	writeLocaleSlides(primary, "##")
	for i, loc := range locales {
		if i == primaryIdx {
			continue
		}
		label := loc.Label
		if label == "" {
			label = loc.Lang
		}
		full.WriteString(fmt.Sprintf("\n## Locale: %s (%s)\n", label, loc.Lang))
		writeLocaleSlides(localeSlides[i], "###")
	}

	return idx.String(), full.String(), nil
}

func parseSlideSections(fragmentHTML string) ([]parsedSlide, error) {
	ctx := &xnethtml.Node{Type: xnethtml.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := xnethtml.ParseFragment(strings.NewReader(fragmentHTML), ctx)
	if err != nil {
		return nil, err
	}
	var sections []*xnethtml.Node
	var collect func(*xnethtml.Node)
	collect = func(n *xnethtml.Node) {
		if n.Type == xnethtml.ElementNode && strings.EqualFold(n.Data, "section") {
			var childSections []*xnethtml.Node
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == xnethtml.ElementNode && strings.EqualFold(c.Data, "section") {
					childSections = append(childSections, c)
				}
			}
			if len(childSections) > 0 {
				for _, cs := range childSections {
					collect(cs)
				}
				return
			}
			sections = append(sections, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	for _, n := range nodes {
		collect(n)
	}

	out := make([]parsedSlide, 0, len(sections))
	for _, sec := range sections {
		out = append(out, extractSingleSlide(sec))
	}
	return out, nil
}

func extractSingleSlide(sec *xnethtml.Node) parsedSlide {
	var bodyBlocks []string
	var notesBlocks []string
	var heading string
	var summary string

	var walk func(*xnethtml.Node)
	walk = func(n *xnethtml.Node) {
		if shouldSkipNode(n) {
			return
		}
		if n.Type == xnethtml.ElementNode && strings.EqualFold(n.Data, "aside") && hasClass(n, "notes") {
			var nb []string
			renderBlocks(n, &nb, 0)
			txt := normalizeMarkdown(strings.Join(nb, "\n\n"))
			if txt == "" {
				txt = collapseSpace(renderInline(n))
			}
			if txt != "" {
				notesBlocks = append(notesBlocks, txt)
			}
			return
		}
		if n.Type == xnethtml.ElementNode {
			tag := strings.ToLower(n.Data)
			switch tag {
			case "h1", "h2", "h3", "h4", "h5", "h6":
				txt := collapseSpace(renderInline(n))
				if txt != "" {
					if heading == "" {
						heading = txt
					} else {
						level := int(tag[1] - '0')
						bodyBlocks = append(bodyBlocks, strings.Repeat("#", level)+" "+txt)
					}
				}
				return
			case "p", "pre", "blockquote", "ul", "ol", "table", "svg":
				var sub []string
				renderBlocks(n, &sub, 0)
				for _, b := range sub {
					if summary == "" && tag == "p" {
						summary = truncateText(b, 120)
					}
					bodyBlocks = append(bodyBlocks, b)
				}
				return
			}
		}
		var inlineBuf strings.Builder
		flushInline := func() {
			txt := collapseSpace(inlineBuf.String())
			inlineBuf.Reset()
			if txt != "" {
				if summary == "" {
					summary = truncateText(txt, 120)
				}
				bodyBlocks = append(bodyBlocks, txt)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if shouldSkipNode(c) {
				continue
			}
			if c.Type == xnethtml.ElementNode && isBlockTag(strings.ToLower(c.Data)) {
				flushInline()
				walk(c)
				continue
			}
			if c.Type == xnethtml.TextNode || c.Type == xnethtml.ElementNode {
				inlineBuf.WriteString(renderInline(c))
			}
		}
		flushInline()
	}
	walk(sec)

	return parsedSlide{
		Heading: heading,
		Summary: summary,
		Body:    normalizeMarkdown(strings.Join(bodyBlocks, "\n\n")),
		Notes:   normalizeMarkdown(strings.Join(notesBlocks, "\n\n")),
	}
}

func hasClass(n *xnethtml.Node, want string) bool {
	for _, field := range strings.Fields(attrVal(n, "class")) {
		if field == want {
			return true
		}
	}
	return false
}

func truncateText(s string, maxRunes int) string {
	r := []rune(collapseSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return strings.TrimSpace(string(r[:maxRunes])) + "..."
}
