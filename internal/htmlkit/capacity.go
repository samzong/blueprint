package htmlkit

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type CapacityIssue struct {
	Index   int
	Code    string
	Message string
}

const (
	maxTopLevelListItems = 8
	maxVisibleChars      = 1600
	maxListNestingDepth  = 3
)

func CheckPresentationCapacity(htmlBytes []byte) []CapacityIssue {
	if len(htmlBytes) == 0 {
		return nil
	}

	var roots []*html.Node
	if looksLikeFullDocument(htmlBytes) {
		doc, err := html.Parse(bytes.NewReader(htmlBytes))
		if err != nil {
			return nil
		}
		roots = []*html.Node{doc}
	} else {
		contextNode := &html.Node{Type: html.ElementNode, DataAtom: atom.Body, Data: "body"}
		parsed, err := html.ParseFragment(bytes.NewReader(htmlBytes), contextNode)
		if err != nil {
			return nil
		}
		roots = parsed
	}

	var sections []*html.Node
	collectLeafSections(roots, &sections)

	var issues []CapacityIssue
	for idx, section := range sections {
		if hasAttrValueFold(section, "data-density", "allow") {
			continue
		}
		stats := measureSectionCapacity(section)
		if stats.topLevelListItems > maxTopLevelListItems {
			issues = append(issues, CapacityIssue{
				Index: idx,
				Code:  "too-many-list-items",
				Message: fmt.Sprintf(
					"section %d has %d top-level list items (max %d)",
					idx+1,
					stats.topLevelListItems,
					maxTopLevelListItems,
				),
			})
		}
		if stats.visibleChars > maxVisibleChars {
			issues = append(issues, CapacityIssue{
				Index: idx,
				Code:  "text-overflow",
				Message: fmt.Sprintf(
					"section %d has %d visible characters (max %d without data-density=\"allow\")",
					idx+1,
					stats.visibleChars,
					maxVisibleChars,
				),
			})
		}
		if stats.maxListDepth > maxListNestingDepth {
			issues = append(issues, CapacityIssue{
				Index: idx,
				Code:  "deep-list-nesting",
				Message: fmt.Sprintf(
					"section %d has list nesting depth %d (max %d)",
					idx+1,
					stats.maxListDepth,
					maxListNestingDepth,
				),
			})
		}
	}

	return issues
}

func collectLeafSections(nodes []*html.Node, out *[]*html.Node) {
	var walk func(n *html.Node) bool
	walk = func(n *html.Node) bool {
		hasSectionDescendant := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if walk(c) {
				hasSectionDescendant = true
			}
		}
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "section") {
			if !hasSectionDescendant {
				*out = append(*out, n)
			}
			return true
		}
		return hasSectionDescendant
	}
	for _, n := range nodes {
		walk(n)
	}
}

type sectionStats struct {
	topLevelListItems int
	visibleChars      int
	maxListDepth      int
}

func measureSectionCapacity(section *html.Node) sectionStats {
	var stats sectionStats
	var textBuf strings.Builder

	var walk func(n *html.Node, listDepth int)
	walk = func(n *html.Node, listDepth int) {
		if n.Type == html.TextNode {
			textBuf.WriteString(n.Data)
			return
		}
		if n.Type != html.ElementNode {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, listDepth)
			}
			return
		}
		tag := strings.ToLower(n.Data)
		if tag == "aside" && hasClassToken(n, "notes") {
			return
		}
		switch tag {
		case "script", "style", "svg", "noscript", "template":
			return
		case "ul", "ol":
			nextDepth := listDepth + 1
			if nextDepth > stats.maxListDepth {
				stats.maxListDepth = nextDepth
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, nextDepth)
			}
			return
		case "li":
			if listDepth == 1 {
				stats.topLevelListItems++
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, listDepth)
		}
	}

	walk(section, 0)
	stats.visibleChars = countCollapsedRunes(textBuf.String())
	return stats
}

func countCollapsedRunes(s string) int {
	count := 0
	inSpace := true
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inSpace {
				count++
				inSpace = true
			}
			continue
		}
		count++
		inSpace = false
	}
	if inSpace && count > 0 {
		count--
	}
	return count
}

func hasAttrValueFold(n *html.Node, key string, expected string) bool {
	for _, attr := range n.Attr {
		if strings.EqualFold(attr.Key, key) && strings.EqualFold(strings.TrimSpace(attr.Val), expected) {
			return true
		}
	}
	return false
}

func hasClassToken(n *html.Node, expected string) bool {
	for _, attr := range n.Attr {
		if !strings.EqualFold(attr.Key, "class") {
			continue
		}
		for _, field := range strings.Fields(attr.Val) {
			if field == expected {
				return true
			}
		}
	}
	return false
}
