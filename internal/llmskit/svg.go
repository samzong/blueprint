package llmskit

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

type svgNode struct {
	ID    string
	Label string
}

type svgEdge struct {
	From  string
	To    string
	Label string
}

type svgGroup struct {
	Name   string
	Labels []string
}

func FromSVG(titleFallback string, svgBytes []byte) (string, error) {
	if !utf8.Valid(svgBytes) {
		return "", fmt.Errorf("svg must be valid UTF-8")
	}
	dec := xml.NewDecoder(bytes.NewReader(svgBytes))
	dec.Strict = true

	var (
		title      string
		desc       string
		viewBox    string
		nodes      []svgNode
		edges      []svgEdge
		groups     []svgGroup
		looseTexts []string

		skipDepth int
		inTitle   bool
		inDesc    bool
		inText    bool
		titleBuf  strings.Builder
		descBuf   strings.Builder
		textBuf   strings.Builder

		nodeStack  []int
		edgeStack  []int
		groupStack []int
		tagStack   []string
	)

	activeIndex := func(stack []int) int {
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i] >= 0 {
				return stack[i]
			}
		}
		return -1
	}

	appendLabel := func(label string) {
		clean := collapseSpace(label)
		if clean == "" {
			return
		}
		if idx := activeIndex(nodeStack); idx >= 0 {
			if nodes[idx].Label == "" {
				nodes[idx].Label = clean
			} else if !strings.Contains(nodes[idx].Label, clean) {
				nodes[idx].Label += " — " + clean
			}
			return
		}
		if idx := activeIndex(edgeStack); idx >= 0 {
			if edges[idx].Label == "" {
				edges[idx].Label = clean
			} else if !strings.Contains(edges[idx].Label, clean) {
				edges[idx].Label += " " + clean
			}
			return
		}
		if idx := activeIndex(groupStack); idx >= 0 {
			groups[idx].Labels = append(groups[idx].Labels, clean)
			return
		}
		looseTexts = append(looseTexts, clean)
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", fmt.Errorf("invalid svg xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			tag := strings.ToLower(t.Name.Local)
			tagStack = append(tagStack, tag)
			if skipDepth > 0 {
				skipDepth++
				continue
			}
			if tag == "defs" || tag == "style" || tag == "script" {
				skipDepth = 1
				continue
			}
			attrs := map[string]string{}
			for _, a := range t.Attr {
				attrs[strings.ToLower(a.Name.Local)] = strings.TrimSpace(a.Value)
			}
			if tag == "svg" && viewBox == "" {
				viewBox = attrs["viewbox"]
			}
			if tag == "title" && title == "" {
				inTitle = true
				titleBuf.Reset()
				continue
			}
			if tag == "desc" && desc == "" {
				inDesc = true
				descBuf.Reset()
				continue
			}
			if nodeID := attrs["data-bp-node"]; nodeID != "" {
				nodes = append(nodes, svgNode{ID: nodeID, Label: attrs["data-bp-label"]})
				nodeStack = append(nodeStack, len(nodes)-1)
			} else {
				nodeStack = append(nodeStack, -1)
			}
			if _, hasEdge := attrs["data-bp-edge"]; hasEdge || (attrs["data-bp-from"] != "" && attrs["data-bp-to"] != "") {
				from, to := attrs["data-bp-from"], attrs["data-bp-to"]
				if from == "" && to == "" {
					if parts := strings.SplitN(attrs["data-bp-edge"], "->", 2); len(parts) == 2 {
						from = strings.TrimSpace(parts[0])
						to = strings.TrimSpace(parts[1])
					}
				}
				if from != "" && to != "" {
					edges = append(edges, svgEdge{From: from, To: to, Label: attrs["data-bp-label"]})
					edgeStack = append(edgeStack, len(edges)-1)
				} else {
					edgeStack = append(edgeStack, -1)
				}
			} else {
				edgeStack = append(edgeStack, -1)
			}
			if tag == "g" && attrs["data-bp-node"] == "" && attrs["data-bp-from"] == "" {
				gName := attrs["aria-label"]
				if gName == "" {
					gName = attrs["id"]
				}
				if gName != "" {
					groups = append(groups, svgGroup{Name: gName})
					groupStack = append(groupStack, len(groups)-1)
				} else {
					groupStack = append(groupStack, -1)
				}
			} else {
				groupStack = append(groupStack, -1)
			}
			if tag == "text" {
				inText = true
				textBuf.Reset()
			}
		case xml.EndElement:
			if len(tagStack) == 0 {
				continue
			}
			top := tagStack[len(tagStack)-1]
			tagStack = tagStack[:len(tagStack)-1]
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			if top == "title" && inTitle {
				inTitle = false
				title = collapseSpace(titleBuf.String())
				continue
			}
			if top == "desc" && inDesc {
				inDesc = false
				desc = collapseSpace(descBuf.String())
				continue
			}
			if top == "text" && inText {
				inText = false
				appendLabel(textBuf.String())
				textBuf.Reset()
			}
			if len(nodeStack) > 0 {
				nodeStack = nodeStack[:len(nodeStack)-1]
			}
			if len(edgeStack) > 0 {
				edgeStack = edgeStack[:len(edgeStack)-1]
			}
			if len(groupStack) > 0 {
				groupStack = groupStack[:len(groupStack)-1]
			}
		case xml.CharData:
			if skipDepth > 0 {
				continue
			}
			if inTitle {
				titleBuf.Write(t)
			}
			if inDesc {
				descBuf.Write(t)
			}
			if inText {
				if textBuf.Len() > 0 && !strings.HasSuffix(textBuf.String(), " ") {
					textBuf.WriteByte(' ')
				}
				textBuf.Write(t)
			}
		}
	}

	if title == "" {
		title = strings.TrimSpace(titleFallback)
	}
	if title == "" {
		title = "SVG Diagram"
	}

	var out strings.Builder
	out.WriteString("# ")
	out.WriteString(title)
	out.WriteString("\n\n")
	if viewBox != "" {
		out.WriteString("> Blueprint SVG diagram (`viewBox: ")
		out.WriteString(viewBox)
		out.WriteString("`)\n")
	} else {
		out.WriteString("> Blueprint SVG diagram\n")
	}
	if desc != "" {
		out.WriteString("> ")
		out.WriteString(desc)
		out.WriteString("\n")
	}

	if len(nodes) > 0 {
		out.WriteString("\n## Nodes\n\n")
		for _, n := range nodes {
			if n.Label != "" {
				out.WriteString(fmt.Sprintf("- `%s`: %s\n", n.ID, n.Label))
			} else {
				out.WriteString(fmt.Sprintf("- `%s`\n", n.ID))
			}
		}
	}

	if len(edges) > 0 {
		out.WriteString("\n## Connections\n\n")
		for _, e := range edges {
			if e.Label != "" {
				out.WriteString(fmt.Sprintf("- `%s` -> `%s`: %s\n", e.From, e.To, e.Label))
			} else {
				out.WriteString(fmt.Sprintf("- `%s` -> `%s`\n", e.From, e.To))
			}
		}
	}

	hasGroupLabels := false
	for _, g := range groups {
		if len(dedupeStrings(g.Labels)) > 0 {
			hasGroupLabels = true
			break
		}
	}
	looseTexts = dedupeStrings(looseTexts)

	if hasGroupLabels || len(looseTexts) > 0 {
		out.WriteString("\n## Labels\n\n")
		for _, g := range groups {
			labels := dedupeStrings(g.Labels)
			if len(labels) == 0 {
				continue
			}
			out.WriteString(fmt.Sprintf("- **%s**: %s\n", g.Name, strings.Join(labels, " · ")))
		}
		for _, label := range looseTexts {
			out.WriteString("- " + label + "\n")
		}
	}

	return out.String(), nil
}
