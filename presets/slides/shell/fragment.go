package shell

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/samzong/blueprint/internal/htmlkit"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *html.Node, key, value string) {
	for i := range n.Attr {
		if n.Attr[i].Key == key {
			n.Attr[i].Val = value
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: value})
}

func meaningful(n *html.Node) bool {
	return n.Type != html.CommentNode && !(n.Type == html.TextNode && strings.TrimSpace(n.Data) == "")
}

func Fragment(content []byte, id string, numbers bool) (string, error) {
	nodes, err := html.ParseFragment(bytes.NewReader(content), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return "", err
	}
	var sections []*html.Node
	var walk func(*html.Node) error
	walk = func(n *html.Node) error {
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if id == "slides" && (a.Key == "data-src" || strings.HasPrefix(a.Key, "data-preview-") || a.Key == "data-notes") {
					return fmt.Errorf("slides: unsupported Reveal attribute %s", a.Key)
				}
				if a.Key == "style" && !PortableCSS([]byte(a.Val)) {
					return fmt.Errorf("%s: inline CSS contains a non-portable URL", id)
				}
			}
			if n.Data == "style" && n.FirstChild != nil && !PortableCSS([]byte(n.FirstChild.Data)) {
				return fmt.Errorf("%s: CSS contains a non-portable URL", id)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	for _, n := range nodes {
		if err := walk(n); err != nil {
			return "", err
		}
		if !meaningful(n) {
			continue
		}
		if id != "pitch" && (n.Type != html.ElementNode || n.Data != "section") {
			return "", fmt.Errorf("%s: expected top-level <section> elements", id)
		}
		if n.Type == html.ElementNode && n.Data == "section" {
			sections = append(sections, n)
		}
		if id == "pitch" {
			var collect func(*html.Node)
			collect = func(p *html.Node) {
				for c := p.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.ElementNode && c.Data == "section" {
						sections = append(sections, c)
					}
					collect(c)
				}
			}
			collect(n)
		}
	}
	if len(sections) == 0 {
		return "", fmt.Errorf("%s: expected at least one <section>", id)
	}
	used := map[string]bool{}
	for _, s := range sections {
		if key := attr(s, "id"); key != "" {
			if used[key] {
				return "", fmt.Errorf("%s: duplicate section id %q", id, key)
			}
			used[key] = true
		}
	}
	for i, s := range sections {
		if id == "slides" {
			var nested []*html.Node
			var collect func(*html.Node)
			collect = func(n *html.Node) {
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.ElementNode && c.Data == "section" {
						nested = append(nested, c)
					}
					collect(c)
				}
			}
			collect(s)
			if len(nested) > 0 {
				for _, child := range nested {
					if child.Parent != s {
						return "", fmt.Errorf("slides: nested slides must be direct children of a top-level section")
					}
				}
				for c := s.FirstChild; c != nil; c = c.NextSibling {
					if meaningful(c) && (c.Type != html.ElementNode || c.Data != "section") {
						return "", fmt.Errorf("slides: vertical stacks cannot mix sections and content")
					}
				}
			}
		} else {
			prefix := "section"
			if id == "briefing" {
				prefix = "slide"
			}
			if attr(s, "id") == "" {
				key := fmt.Sprintf("%s-%02d", prefix, i+1)
				for used[key] {
					key += "-auto"
				}
				setAttr(s, "id", key)
				used[key] = true
			}
			if id == "briefing" {
				classes := strings.Fields(attr(s, "class"))
				found := false
				for _, c := range classes {
					if c == "slide" {
						found = true
					}
				}
				if !found {
					setAttr(s, "class", strings.TrimSpace(attr(s, "class")+" slide"))
				}
				hasNumber := false
				for c := s.FirstChild; c != nil; c = c.NextSibling {
					for _, cl := range strings.Fields(attr(c, "class")) {
						if cl == "slide-num" {
							hasNumber = true
						}
					}
				}
				if numbers && !hasNumber && attr(s, "data-slide-number") != "false" {
					badge := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div, Attr: []html.Attribute{{Key: "class", Val: "slide-num"}}}
					badge.AppendChild(&html.Node{Type: html.TextNode, Data: fmt.Sprintf("%02d / %02d", i+1, len(sections))})
					s.AppendChild(badge)
				}
			}
		}
	}
	var out bytes.Buffer
	for _, n := range nodes {
		if err := html.Render(&out, n); err != nil {
			return "", err
		}
	}
	if issues := htmlkit.CheckPresentationCapacity(out.Bytes()); len(issues) > 0 {
		return "", fmt.Errorf("%s: %s", id, issues[0].Message)
	}
	return out.String(), nil
}

func PortableCSS(css []byte) bool {
	ins := htmlkit.InspectCSS(css)
	if ins.HasFileURL || ins.HasImport {
		return false
	}
	for _, u := range ins.URLs {
		if !strings.HasPrefix(u, "data:") && !strings.HasPrefix(u, "#") {
			return false
		}
	}
	return true
}
