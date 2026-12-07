package bundler

import (
	"bytes"
	"encoding/json"
	"html"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var closingScript = regexp.MustCompile(`(?i)</script`)
var closingStyle = regexp.MustCompile(`(?i)</style`)

func inlineHTML(title, lang, css string, js []byte, imports map[string]string) []byte {
	if lang == "" {
		lang = "en"
	}
	importMapTag := ""
	if raw := marshalImportMap(imports); raw != "" {
		importMapTag = "<script type=\"importmap\">" + raw + "</script>"
	}
	return []byte("<!doctype html>\n<html lang=\"" + html.EscapeString(lang) + "\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>" + html.EscapeString(title) + "</title>" + importMapTag + "<script src=\"" + html.EscapeString(TailwindBrowserCDNURL()) + "\"></script><style type=\"text/tailwindcss\">" + TailwindThemeCSS() + "</style><style>" + closingStyle.ReplaceAllString(css, `<\/style`) + "</style></head><body><div id=\"root\"></div><script type=\"module\">" + closingScript.ReplaceAllString(string(js), `<\/script`) + "\n//-->\n</script></body></html>\n")
}

func mergeImportMapNode(node *xhtml.Node, defaults map[string]string) {
	if len(defaults) == 0 {
		return
	}
	var raw strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == xhtml.TextNode {
			raw.WriteString(child.Data)
		}
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw.String()), &payload); err != nil || payload == nil {
		payload = map[string]any{}
	}
	existing, _ := payload["imports"].(map[string]any)
	if existing == nil {
		existing = map[string]any{}
	}
	for k, v := range defaults {
		if _, ok := existing[k]; !ok {
			existing[k] = v
		}
	}
	payload["imports"] = existing
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		node.RemoveChild(child)
		child = next
	}
	node.AppendChild(&xhtml.Node{
		Type: xhtml.TextNode,
		Data: closingScript.ReplaceAllString(string(encoded), `<\/script`),
	})
}

func appHTML(shell []byte, title, lang string, imports map[string]string) ([]byte, error) {
	if len(shell) == 0 {
		shell = []byte("<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"></head><body><div id=\"root\"></div></body></html>")
	}
	doc, err := xhtml.Parse(bytes.NewReader(shell))
	if err != nil {
		return nil, err
	}
	var head, body, htmlNode, importMapNode *xhtml.Node
	rootFound, titleFound, tailwindScriptFound, tailwindThemeFound := false, false, false, false
	var visit func(*xhtml.Node)
	visit = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			switch n.DataAtom {
			case atom.Html:
				htmlNode = n
			case atom.Head:
				head = n
			case atom.Body:
				body = n
			case atom.Title:
				titleFound = true
			case atom.Script:
				src := attr(n, "src")
				if strings.Contains(src, "@tailwindcss/browser") || strings.Contains(src, "cdn.tailwindcss.com") {
					tailwindScriptFound = true
				}
				if strings.EqualFold(strings.TrimSpace(attr(n, "type")), "importmap") && importMapNode == nil {
					importMapNode = n
				}
			case atom.Style:
				if strings.EqualFold(strings.TrimSpace(attr(n, "type")), "text/tailwindcss") {
					tailwindThemeFound = true
				}
			}
			if attr(n, "id") == "root" {
				rootFound = true
			}
		}
		for child := n.FirstChild; child != nil; {
			next := child.NextSibling
			src := attr(child, "src")
			href := attr(child, "href")
			devScript := child.DataAtom == atom.Script && attr(child, "type") == "module" && src != "" && !externalURL(src)
			devCSS := child.DataAtom == atom.Link && attr(child, "rel") == "stylesheet" && (strings.HasPrefix(href, "/src/") || strings.HasPrefix(href, "./src/"))
			oldBundle := (child.DataAtom == atom.Link && href == "./assets/app.css")
			if devScript || devCSS || oldBundle {
				n.RemoveChild(child)
			} else {
				visit(child)
			}
			child = next
		}
	}
	visit(doc)
	if lang == "" {
		lang = "en"
	}
	if attr(htmlNode, "lang") == "" {
		htmlNode.Attr = append(htmlNode.Attr, xhtml.Attribute{Key: "lang", Val: lang})
	}
	if !titleFound {
		n := element(atom.Title)
		n.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: title})
		head.AppendChild(n)
	}
	if len(imports) > 0 {
		if importMapNode != nil {
			mergeImportMapNode(importMapNode, imports)
		} else if raw := marshalImportMap(imports); raw != "" {
			im := element(atom.Script, "type", "importmap")
			im.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: raw})
			head.AppendChild(im)
		}
	}
	if !tailwindScriptFound {
		head.AppendChild(element(atom.Script, "src", TailwindBrowserCDNURL()))
	}
	if !tailwindThemeFound {
		tw := element(atom.Style, "type", "text/tailwindcss")
		tw.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: TailwindThemeCSS()})
		head.AppendChild(tw)
	}
	head.AppendChild(element(atom.Link, "rel", "stylesheet", "href", "./assets/app.css"))
	if !rootFound {
		body.AppendChild(element(atom.Div, "id", "root"))
	}
	body.AppendChild(element(atom.Script, "type", "module", "src", "./assets/app.js"))
	var out bytes.Buffer
	if err = xhtml.Render(&out, doc); err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(bytes.ToLower(out.Bytes()), []byte("<!doctype")) {
		return append([]byte("<!doctype html>\n"), out.Bytes()...), nil
	}
	return out.Bytes(), nil
}

func element(a atom.Atom, attrs ...string) *xhtml.Node {
	n := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: a, Data: a.String()}
	for i := 0; i < len(attrs); i += 2 {
		n.Attr = append(n.Attr, xhtml.Attribute{Key: attrs[i], Val: attrs[i+1]})
	}
	return n
}

func attr(n *xhtml.Node, key string) string {
	if n != nil {
		for _, a := range n.Attr {
			if a.Key == key {
				return a.Val
			}
		}
	}
	return ""
}

func externalURL(s string) bool {
	return strings.HasPrefix(s, "//") || strings.Contains(strings.SplitN(s, "/", 2)[0], ":")
}
