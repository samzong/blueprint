package slides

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

func meaningful(n *html.Node) bool {
	return n.Type != html.CommentNode && !(n.Type == html.TextNode && strings.TrimSpace(n.Data) == "")
}

func compileFragment(content []byte) (string, error) {
	nodes, err := html.ParseFragment(bytes.NewReader(content), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return "", err
	}
	var sections []*html.Node
	var walk func(*html.Node) error
	walk = func(n *html.Node) error {
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "data-src" || strings.HasPrefix(a.Key, "data-preview-") || a.Key == "data-notes" {
					return fmt.Errorf("slides: unsupported Reveal attribute %s", a.Key)
				}
				if a.Key == "style" && !portableCSS([]byte(a.Val)) {
					return fmt.Errorf("slides: inline CSS contains a non-portable URL")
				}
			}
			if n.Data == "style" && n.FirstChild != nil && !portableCSS([]byte(n.FirstChild.Data)) {
				return fmt.Errorf("slides: CSS contains a non-portable URL")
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
		if n.Type != html.ElementNode || n.Data != "section" {
			return "", fmt.Errorf("slides: expected top-level <section> elements")
		}
		sections = append(sections, n)
	}
	if len(sections) == 0 {
		return "", fmt.Errorf("slides: expected at least one <section>")
	}
	used := map[string]bool{}
	for _, s := range sections {
		if key := attr(s, "id"); key != "" {
			if used[key] {
				return "", fmt.Errorf("slides: duplicate section id %q", key)
			}
			used[key] = true
		}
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
	}
	var out bytes.Buffer
	for _, n := range nodes {
		if err := html.Render(&out, n); err != nil {
			return "", err
		}
	}
	if issues := htmlkit.CheckPresentationCapacity(out.Bytes()); len(issues) > 0 {
		msgs := make([]string, len(issues))
		for i, issue := range issues {
			msgs[i] = issue.Message
		}
		return "", fmt.Errorf("slides: %s", strings.Join(msgs, "; "))
	}
	return out.String(), nil
}

func portableCSS(css []byte) bool {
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
