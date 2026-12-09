package htmlkit

import (
	"bytes"
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

type HTMLInspection struct {
	HasFileURL          bool
	HasUnresolvedMarker bool
	LocalAssets         []string
	HiddenAssets        []string
	Title               string
	HasDoctype          bool
}

var urlAttributeSet = map[string]struct{}{
	"src":                    {},
	"href":                   {},
	"poster":                 {},
	"data":                   {},
	"action":                 {},
	"formaction":             {},
	"xlink:href":             {},
	"cite":                   {},
	"data-background-image":  {},
	"data-background-video":  {},
	"data-background-iframe": {},
}

type documentMeta struct {
	inspection HTMLInspection
	hasHTML    bool
	hasHead    bool
	hasBody    bool
}

func InspectHTML(htmlBytes []byte) HTMLInspection {
	return inspectDocument(htmlBytes).inspection
}

func inspectDocument(htmlBytes []byte) documentMeta {
	var meta documentMeta
	if len(htmlBytes) == 0 {
		return meta
	}

	seenLocal := make(map[string]struct{})
	seenHidden := make(map[string]struct{})

	recordURL := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		if IsFileURL(trimmed) {
			meta.inspection.HasFileURL = true
			return
		}
		if isRelativeLocalAsset(trimmed) {
			if _, ok := seenLocal[trimmed]; !ok {
				seenLocal[trimmed] = struct{}{}
				meta.inspection.LocalAssets = append(meta.inspection.LocalAssets, trimmed)
			}
			if hasHiddenSegment(trimmed) {
				if _, ok := seenHidden[trimmed]; !ok {
					seenHidden[trimmed] = struct{}{}
					meta.inspection.HiddenAssets = append(meta.inspection.HiddenAssets, trimmed)
				}
			}
		}
	}

	recordCSS := func(cssBytes []byte) {
		cssIns := InspectCSS(cssBytes)
		if cssIns.HasFileURL {
			meta.inspection.HasFileURL = true
		}
		for _, u := range cssIns.URLs {
			recordURL(u)
		}
		for _, h := range cssIns.HiddenPaths {
			if _, ok := seenHidden[h]; !ok {
				seenHidden[h] = struct{}{}
				meta.inspection.HiddenAssets = append(meta.inspection.HiddenAssets, h)
			}
		}
	}

	z := html.NewTokenizer(bytes.NewReader(htmlBytes))
	inScript := 0
	inStyle := 0
	inTitle := 0
	svgDepth := 0
	var titleBuf strings.Builder

	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		switch tt {
		case html.DoctypeToken:
			meta.inspection.HasDoctype = true
		case html.StartTagToken, html.SelfClosingTagToken:
			nameBytes, hasAttr := z.TagName()
			tag := strings.ToLower(string(nameBytes))
			switch tag {
			case "html":
				meta.hasHTML = true
			case "head":
				meta.hasHead = true
			case "body":
				meta.hasBody = true
			}
			if tt == html.StartTagToken {
				switch tag {
				case "script":
					inScript++
				case "style":
					inStyle++
				case "svg":
					svgDepth++
				case "title":
					if svgDepth == 0 && meta.inspection.Title == "" {
						inTitle++
					}
				}
			}
			var linkRel, linkType, linkHref string
			type rawAttr struct {
				key string
				val string
			}
			var attrs []rawAttr
			for hasAttr {
				kBytes, vBytes, more := z.TagAttr()
				hasAttr = more
				if hasTemplateMarker(vBytes) {
					meta.inspection.HasUnresolvedMarker = true
				}
				key := strings.ToLower(string(kBytes))
				val := string(vBytes)
				if tag == "link" {
					switch key {
					case "rel":
						linkRel = val
					case "type":
						linkType = val
					case "href":
						linkHref = val
					}
				}
				attrs = append(attrs, rawAttr{key: key, val: val})
			}
			skipCompanionHref := tag == "link" && isAlternateMarkdownCompanion(linkRel, linkType, linkHref)
			for _, attr := range attrs {
				if _, isURL := urlAttributeSet[attr.key]; isURL {
					if skipCompanionHref && attr.key == "href" {
						trimmed := strings.TrimSpace(attr.val)
						if IsFileURL(trimmed) {
							meta.inspection.HasFileURL = true
						} else if hasHiddenSegment(trimmed) {
							if _, ok := seenHidden[trimmed]; !ok {
								seenHidden[trimmed] = struct{}{}
								meta.inspection.HiddenAssets = append(meta.inspection.HiddenAssets, trimmed)
							}
						}
						continue
					}
					recordURL(attr.val)
				} else if attr.key == "srcset" || attr.key == "imagesrcset" {
					for _, candidate := range parseSrcsetURLs(attr.val) {
						recordURL(candidate)
					}
				} else if attr.key == "style" {
					recordCSS([]byte(attr.val))
				}
			}
		case html.EndTagToken:
			nameBytes, _ := z.TagName()
			tag := strings.ToLower(string(nameBytes))
			switch tag {
			case "script":
				if inScript > 0 {
					inScript--
				}
			case "style":
				if inStyle > 0 {
					inStyle--
				}
			case "svg":
				if svgDepth > 0 {
					svgDepth--
				}
			case "title":
				if inTitle > 0 {
					inTitle--
					if meta.inspection.Title == "" {
						meta.inspection.Title = strings.TrimSpace(titleBuf.String())
					}
					titleBuf.Reset()
				}
			}
		case html.TextToken:
			text := z.Text()
			if inStyle > 0 {
				recordCSS(text)
			}
			if inScript == 0 && hasTemplateMarker(text) {
				meta.inspection.HasUnresolvedMarker = true
			}
			if inTitle > 0 {
				titleBuf.Write(text)
			}
		}
	}

	return meta
}

func CheckDocumentBasics(entry string, htmlBytes []byte) error {
	meta := inspectDocument(htmlBytes)
	var errs []string
	if !meta.hasHTML {
		errs = append(errs, "missing <html>")
	}
	if !meta.hasHead {
		errs = append(errs, "missing <head>")
	}
	if !meta.hasBody {
		errs = append(errs, "missing <body>")
	}
	if meta.inspection.HasUnresolvedMarker {
		errs = append(errs, "contains unresolved template markers")
	}
	if meta.inspection.HasFileURL {
		errs = append(errs, "contains file:// URLs")
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s: %s", entry, strings.Join(errs, ", "))
	}
	return nil
}

func CheckExternalHTML(entry string, htmlBytes []byte, allowLocalAssets bool) ([]string, error) {
	ins := InspectHTML(htmlBytes)
	if ins.HasFileURL {
		return nil, fmt.Errorf("%s: contains file:// URLs", entry)
	}
	if len(ins.HiddenAssets) > 0 {
		return nil, fmt.Errorf(
			"%s: hidden path %q is excluded from deployment; inline the asset or copy it into a visible folder such as assets/",
			entry,
			ins.HiddenAssets[0],
		)
	}
	if !allowLocalAssets && len(ins.LocalAssets) > 0 {
		return nil, fmt.Errorf(
			"%s: local relative assets (%s) cannot upload with a single HTML file. Move the HTML file (renamed to index.html) and its relative assets into a dedicated folder, then run blueprint deploy <folder>.",
			entry,
			strings.Join(ins.LocalAssets, ", "),
		)
	}
	return ins.LocalAssets, nil
}

func isAlternateMarkdownCompanion(rel, mediaType, href string) bool {
	hasAlternate := false
	for _, field := range strings.Fields(strings.ToLower(rel)) {
		if field == "alternate" {
			hasAlternate = true
			break
		}
	}
	if !hasAlternate {
		return false
	}
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if semi := strings.IndexByte(mt, ';'); semi >= 0 {
		mt = strings.TrimSpace(mt[:semi])
	}
	if mt != "text/markdown" {
		return false
	}
	clean := strings.TrimPrefix(strings.TrimSpace(href), "./")
	return clean == "llms.txt" || clean == "llms-full.txt"
}

func hasTemplateMarker(b []byte) bool {
	offset := 0
	for {
		idx := bytes.Index(b[offset:], []byte("{{"))
		if idx < 0 {
			return false
		}
		start := offset + idx + 2
		end := bytes.Index(b[start:], []byte("}}"))
		if end < 0 {
			return false
		}
		if end > 0 && bytes.IndexByte(b[start:start+end], '}') < 0 {
			return true
		}
		offset = start
	}
}

func isASCIIWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func parseSrcsetURLs(srcset string) []string {
	var urls []string
	i := 0
	n := len(srcset)
	for i < n {
		for i < n && (isASCIIWhitespace(srcset[i]) || srcset[i] == ',') {
			i++
		}
		if i >= n {
			break
		}
		start := i
		if i+5 <= n && strings.EqualFold(srcset[i:i+5], "data:") {
			for i < n && !isASCIIWhitespace(srcset[i]) {
				i++
			}
			candidate := srcset[start:i]
			if strings.HasSuffix(candidate, ",") && i < n {
				candidate = candidate[:len(candidate)-1]
				i--
			}
			urls = append(urls, candidate)
			for i < n && srcset[i] != ',' {
				i++
			}
			if i < n && srcset[i] == ',' {
				i++
			}
			continue
		}
		for i < n && !isASCIIWhitespace(srcset[i]) && srcset[i] != ',' {
			i++
		}
		if candidate := srcset[start:i]; candidate != "" {
			urls = append(urls, candidate)
		}
		if i < n && srcset[i] == ',' {
			i++
			continue
		}
		for i < n && srcset[i] != ',' {
			i++
		}
		if i < n && srcset[i] == ',' {
			i++
		}
	}
	return urls
}
