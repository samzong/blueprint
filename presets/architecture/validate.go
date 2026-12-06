package architecture

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/svgkit"
	"golang.org/x/net/html"
)

const sourceMarker = "data-blueprint-diagram"

var (
	xmlDeclPattern      = regexp.MustCompile(`(?is)^\s*<\?xml[^>]*>\s*`)
	closingStylePattern = regexp.MustCompile(`(?i)</style`)
	cssImageSetPattern  = regexp.MustCompile(`(?i)(?:-webkit-)?image-set\s*\(`)
	dataImagePattern    = regexp.MustCompile(`(?i)^data:image/`)
	forbiddenElements   = map[string]struct{}{
		"animate":          {},
		"animatemotion":    {},
		"animatetransform": {},
		"embed":            {},
		"foreignobject":    {},
		"iframe":           {},
		"object":           {},
		"script":           {},
		"set":              {},
	}
)

type diagramSource struct {
	Width  int
	Height int
	SVG    string
	Title  string
}

func parseDiagramSource(raw []byte, filename string) (diagramSource, error) {
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	cleaned := strings.TrimSpace(xmlDeclPattern.ReplaceAllString(string(trimmed), ""))
	if cleaned == "" {
		return diagramSource{}, fmt.Errorf("%s: expected exactly one root <svg> element", filename)
	}
	if strings.Contains(cleaned, "<![CDATA[") {
		return diagramSource{}, fmt.Errorf("%s: CDATA sections are not allowed in SVG", filename)
	}

	if _, err := svgkit.ValidateSVG([]byte(cleaned)); err != nil {
		return diagramSource{}, fmt.Errorf("%s: %w", filename, err)
	}

	decoder := xml.NewDecoder(strings.NewReader(cleaned))
	decoder.Strict = true

	var stack []string
	rootSeen := false
	inTitle := 0
	inDesc := 0
	inStyle := 0
	var titleBuf strings.Builder
	var descBuf strings.Builder
	var styleBuf strings.Builder
	var title string
	var desc string
	ids := make(map[string]struct{})
	var width, height int

	for {
		tok, err := decoder.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return diagramSource{}, fmt.Errorf("%s: invalid SVG XML: %w", filename, err)
		}

		switch t := tok.(type) {
		case xml.ProcInst, xml.Directive:
			return diagramSource{}, fmt.Errorf("%s: XML directives and processing instructions are not allowed in SVG", filename)
		case xml.StartElement:
			lower := strings.ToLower(t.Name.Local)
			if !rootSeen {
				if lower != "svg" {
					return diagramSource{}, fmt.Errorf("%s: expected exactly one root <svg> element", filename)
				}
				rootSeen = true
				var hasXMLNS, hasMarker, hasWidth, hasHeight bool
				var rawViewBox string
				for _, attr := range t.Attr {
					name := xmlAttrName(attr.Name)
					nameLower := strings.ToLower(name)
					val := strings.TrimSpace(attr.Value)
					if attr.Name.Space == "" && attr.Name.Local == "xmlns" && val == "http://www.w3.org/2000/svg" {
						hasXMLNS = true
					}
					switch nameLower {
					case sourceMarker:
						if val == "true" {
							hasMarker = true
						}
					case "width":
						hasWidth = true
					case "height":
						hasHeight = true
					case "viewbox":
						rawViewBox = val
					}
				}
				if !hasXMLNS {
					return diagramSource{}, fmt.Errorf("%s: root SVG must declare xmlns=\"http://www.w3.org/2000/svg\"", filename)
				}
				if !hasMarker {
					return diagramSource{}, fmt.Errorf("%s: root SVG must declare %s=\"true\"", filename, sourceMarker)
				}
				if hasWidth || hasHeight {
					return diagramSource{}, fmt.Errorf("%s: root SVG dimensions must come from viewBox, not width or height", filename)
				}
				w, h, err := parsePositiveIntegerViewBox(rawViewBox, filename)
				if err != nil {
					return diagramSource{}, err
				}
				width, height = w, h
			} else {
				if len(stack) == 0 {
					return diagramSource{}, fmt.Errorf("%s: expected exactly one root <svg> element", filename)
				}
				if lower == "svg" {
					return diagramSource{}, fmt.Errorf("%s: nested SVG elements are not supported", filename)
				}
			}

			if _, forbidden := forbiddenElements[lower]; forbidden {
				return diagramSource{}, fmt.Errorf("%s: unsafe <%s> element", filename, t.Name.Local)
			}

			stack = append(stack, lower)
			if lower == "title" && title == "" {
				inTitle++
			}
			if lower == "desc" && desc == "" {
				inDesc++
			}
			if lower == "style" {
				inStyle++
				styleBuf.Reset()
			}

			for _, attr := range t.Attr {
				name := xmlAttrName(attr.Name)
				nameLower := strings.ToLower(name)
				val := strings.TrimSpace(attr.Value)

				if strings.HasPrefix(nameLower, "on") {
					return diagramSource{}, fmt.Errorf("%s: unsafe event handler attribute %s", filename, name)
				}
				if nameLower == "id" {
					if _, dup := ids[val]; dup {
						return diagramSource{}, fmt.Errorf("%s: duplicate SVG id %q", filename, val)
					}
					ids[val] = struct{}{}
				}
				if nameLower == "href" || nameLower == "xlink:href" || nameLower == "src" {
					safeFragment := strings.HasPrefix(val, "#")
					safeImage := lower == "image" && dataImagePattern.MatchString(val)
					if !safeFragment && !safeImage {
						return diagramSource{}, fmt.Errorf("%s: external SVG reference in %s", filename, name)
					}
				}
				if nameLower == "style" {
					if err := assertInlineSVGCSS(attr.Value, filename, "attribute "+name); err != nil {
						return diagramSource{}, err
					}
				}
			}

		case xml.EndElement:
			if len(stack) == 0 {
				return diagramSource{}, fmt.Errorf("%s: unexpected closing tag", filename)
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if top == "title" && inTitle > 0 {
				inTitle--
				if title == "" {
					title = strings.TrimSpace(titleBuf.String())
				}
				titleBuf.Reset()
			}
			if top == "desc" && inDesc > 0 {
				inDesc--
				if desc == "" {
					desc = strings.TrimSpace(descBuf.String())
				}
				descBuf.Reset()
			}
			if top == "style" && inStyle > 0 {
				inStyle--
				if err := assertInlineSVGCSS(styleBuf.String(), filename, "style"); err != nil {
					return diagramSource{}, err
				}
				styleBuf.Reset()
			}

		case xml.CharData:
			if len(stack) == 0 && len(bytes.TrimSpace(t)) > 0 {
				return diagramSource{}, fmt.Errorf("%s: expected exactly one root <svg> element", filename)
			}
			if inTitle > 0 {
				titleBuf.Write(t)
			}
			if inDesc > 0 {
				descBuf.Write(t)
			}
			if inStyle > 0 {
				styleBuf.Write(t)
			}
		}
	}

	if title == "" {
		return diagramSource{}, fmt.Errorf("%s: SVG must contain a non-empty <title>", filename)
	}
	if desc == "" {
		return diagramSource{}, fmt.Errorf("%s: SVG must contain a non-empty <desc>", filename)
	}
	if err := verifyHTML5SVGFragment(cleaned, filename); err != nil {
		return diagramSource{}, err
	}

	return diagramSource{
		Width:  width,
		Height: height,
		SVG:    cleaned,
		Title:  title,
	}, nil
}

func verifyHTML5SVGFragment(svg string, filename string) error {
	z := html.NewTokenizer(strings.NewReader(svg))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			if err := z.Err(); err != nil && err != io.EOF {
				return fmt.Errorf("%s: invalid HTML5 SVG fragment: %w", filename, err)
			}
			return nil
		}
		if tt == html.StartTagToken || tt == html.SelfClosingTagToken {
			nameBytes, hasAttr := z.TagName()
			lower := strings.ToLower(string(nameBytes))
			if _, forbidden := forbiddenElements[lower]; forbidden {
				return fmt.Errorf("%s: unsafe <%s> element", filename, lower)
			}
			for hasAttr {
				k, _, more := z.TagAttr()
				hasAttr = more
				if strings.HasPrefix(strings.ToLower(string(k)), "on") {
					return fmt.Errorf("%s: unsafe event handler attribute %s", filename, string(k))
				}
			}
		}
	}
}

func xmlAttrName(name xml.Name) string {
	switch name.Space {
	case "http://www.w3.org/1999/xlink", "xlink":
		return "xlink:" + name.Local
	case "http://www.w3.org/XML/1998/namespace", "xml":
		return "xml:" + name.Local
	default:
		return name.Local
	}
}

func parsePositiveIntegerViewBox(raw string, filename string) (int, int, error) {
	if raw == "" {
		return 0, 0, fmt.Errorf("%s: root SVG must have a valid viewBox", filename)
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == ','
	})
	if len(fields) != 4 {
		return 0, 0, fmt.Errorf("%s: root SVG must have a valid viewBox", filename)
	}
	var nums [4]float64
	for i, f := range fields {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, 0, fmt.Errorf("%s: root SVG must have a valid viewBox", filename)
		}
		nums[i] = v
	}
	w, h := nums[2], nums[3]
	if w <= 0 || h <= 0 || w != math.Trunc(w) || h != math.Trunc(h) || w > math.MaxInt || h > math.MaxInt {
		return 0, 0, fmt.Errorf("%s: viewBox width and height must be positive integers", filename)
	}
	return int(w), int(h), nil
}

func assertInlineSVGCSS(cssText string, filename string, location string) error {
	if closingStylePattern.MatchString(cssText) || strings.Contains(cssText, `\`) || cssImageSetPattern.MatchString(cssText) {
		return fmt.Errorf("%s: unsafe CSS syntax in SVG %s", filename, location)
	}
	ins := htmlkit.InspectCSS([]byte(cssText))
	if ins.HasImport || ins.HasFileURL {
		return fmt.Errorf("%s: external reference in SVG %s", filename, location)
	}
	for _, u := range ins.URLs {
		trimmed := strings.TrimSpace(u)
		if strings.HasPrefix(trimmed, "#") || dataImagePattern.MatchString(trimmed) {
			continue
		}
		return fmt.Errorf("%s: external reference in SVG %s", filename, location)
	}
	return nil
}

func hasArchitecturePresetAttr(htmlBytes []byte) bool {
	z := html.NewTokenizer(bytes.NewReader(htmlBytes))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return false
		}
		if tt == html.StartTagToken {
			name, hasAttr := z.TagName()
			if strings.EqualFold(string(name), "html") {
				for hasAttr {
					k, v, more := z.TagAttr()
					hasAttr = more
					if strings.EqualFold(string(k), "data-blueprint-preset") && string(v) == "architecture" {
						return true
					}
				}
				return false
			}
		}
	}
}

func extractDiagramSVG(htmlBytes []byte, filename string) ([]byte, error) {
	z := html.NewTokenizer(bytes.NewReader(htmlBytes))
	var captured [][]byte
	var current bytes.Buffer
	depth := 0
	capturing := false

	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		raw := z.Raw()
		switch tt {
		case html.StartTagToken:
			nameBytes, hasAttr := z.TagName()
			tag := strings.ToLower(string(nameBytes))
			if capturing {
				if tag == "svg" {
					depth++
				}
				current.Write(raw)
				continue
			}
			if tag == "svg" {
				isDiagram := false
				for hasAttr {
					k, v, more := z.TagAttr()
					hasAttr = more
					if strings.EqualFold(string(k), sourceMarker) && string(v) == "true" {
						isDiagram = true
					}
				}
				if isDiagram {
					capturing = true
					depth = 1
					current.Reset()
					current.Write(raw)
				}
			}
		case html.SelfClosingTagToken:
			if capturing {
				current.Write(raw)
				continue
			}
			nameBytes, hasAttr := z.TagName()
			if strings.EqualFold(string(nameBytes), "svg") {
				for hasAttr {
					k, v, more := z.TagAttr()
					hasAttr = more
					if strings.EqualFold(string(k), sourceMarker) && string(v) == "true" {
						captured = append(captured, append([]byte(nil), raw...))
						break
					}
				}
			}
		case html.EndTagToken:
			if capturing {
				current.Write(raw)
				nameBytes, _ := z.TagName()
				if strings.EqualFold(string(nameBytes), "svg") {
					depth--
					if depth == 0 {
						captured = append(captured, append([]byte(nil), current.Bytes()...))
						capturing = false
					}
				}
			}
		default:
			if capturing {
				current.Write(raw)
			}
		}
	}

	if capturing || len(captured) != 1 {
		return nil, fmt.Errorf("%s: expected exactly one Blueprint diagram SVG", filename)
	}
	return captured[0], nil
}
