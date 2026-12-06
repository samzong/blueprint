package svgkit

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/samzong/blueprint/internal/htmlkit"
)

type SVGMetadata struct {
	Width   float64
	Height  float64
	ViewBox string
}

var visualSVGElements = map[string]struct{}{
	"path":     {},
	"rect":     {},
	"circle":   {},
	"ellipse":  {},
	"line":     {},
	"polyline": {},
	"polygon":  {},
	"text":     {},
	"tspan":    {},
	"image":    {},
	"use":      {},
	"mesh":     {},
}

var svgURLAttributes = map[string]struct{}{
	"href":       {},
	"xlink:href": {},
	"src":        {},
	"action":     {},
	"formaction": {},
	"data":       {},
}

func ValidateSVG(svgBytes []byte) (*SVGMetadata, error) {
	trimmed := bytes.TrimPrefix(svgBytes, []byte{0xEF, 0xBB, 0xBF})
	trimmed = bytes.TrimSpace(trimmed)
	if len(trimmed) == 0 {
		return nil, errors.New("svg is empty")
	}

	decoder := xml.NewDecoder(bytes.NewReader(trimmed))
	decoder.Strict = true

	var stack []string
	rootSeen := false
	inDefs := 0
	inStyle := 0
	hasVisualContent := false
	var styleBuf strings.Builder

	var rawViewBox string
	var rawWidth string
	var rawHeight string

	for {
		tok, err := decoder.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("invalid svg xml: %w", err)
		}

		switch t := tok.(type) {
		case xml.Directive:
			if strings.Contains(strings.ToUpper(string(t)), "ENTITY") {
				return nil, errors.New("unsafe xml entity directive in svg")
			}
		case xml.StartElement:
			local := t.Name.Local
			lower := strings.ToLower(local)

			if !rootSeen {
				if lower != "svg" {
					return nil, fmt.Errorf("expected root <svg> element, got <%s>", local)
				}
				if t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg" {
					return nil, fmt.Errorf("invalid svg namespace %q", t.Name.Space)
				}
				rootSeen = true
			} else if len(stack) == 0 {
				return nil, fmt.Errorf("unexpected trailing element <%s> outside root <svg>", local)
			}

			if lower == "script" {
				return nil, errors.New("unsafe <script> element in svg")
			}

			isRoot := len(stack) == 0
			stack = append(stack, lower)
			if lower == "defs" {
				inDefs++
			}
			if lower == "style" {
				inStyle++
				styleBuf.Reset()
			}
			if inDefs == 0 {
				if _, ok := visualSVGElements[lower]; ok {
					hasVisualContent = true
				}
			}

			for _, attr := range t.Attr {
				attrName := attrFullName(attr.Name)
				attrLower := strings.ToLower(attrName)
				attrVal := strings.TrimSpace(attr.Value)

				if strings.HasPrefix(attrLower, "on") {
					return nil, fmt.Errorf("unsafe event handler attribute %s", attrName)
				}

				if isRoot {
					switch attrLower {
					case "viewbox":
						rawViewBox = attrVal
					case "width":
						rawWidth = attrVal
					case "height":
						rawHeight = attrVal
					}
				}

				if _, isURL := svgURLAttributes[attrLower]; isURL {
					if err := validateSVGURLAttr(lower, attrName, attrVal); err != nil {
						return nil, err
					}
				} else if attrLower == "style" {
					if err := validateSVGCSS([]byte(attr.Value)); err != nil {
						return nil, err
					}
				}
			}

		case xml.EndElement:
			if len(stack) == 0 {
				return nil, errors.New("unexpected closing tag in svg")
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if top == "defs" && inDefs > 0 {
				inDefs--
			}
			if top == "style" && inStyle > 0 {
				inStyle--
				if err := validateSVGCSS([]byte(styleBuf.String())); err != nil {
					return nil, err
				}
				styleBuf.Reset()
			}

		case xml.CharData:
			if inStyle > 0 {
				styleBuf.Write(t)
			}
		}
	}

	if !rootSeen {
		return nil, errors.New("missing root <svg> element")
	}
	if !hasVisualContent {
		return nil, errors.New("svg has no visual content")
	}

	meta, err := resolveSVGDimensions(rawWidth, rawHeight, rawViewBox)
	if err != nil {
		return nil, err
	}
	return meta, nil
}

func attrFullName(name xml.Name) string {
	switch name.Space {
	case "http://www.w3.org/1999/xlink", "xlink":
		return "xlink:" + name.Local
	case "http://www.w3.org/XML/1998/namespace", "xml":
		return "xml:" + name.Local
	default:
		return name.Local
	}
}

func validateSVGURLAttr(tag string, attrName string, value string) error {
	if value == "" {
		return nil
	}
	clean := stripSVGURLControls(value)
	lower := strings.ToLower(clean)
	if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "vbscript:") || strings.HasPrefix(lower, "file:") {
		return fmt.Errorf("unsafe url in %s", attrName)
	}
	if tag == "image" {
		if strings.HasPrefix(clean, "#") || strings.HasPrefix(lower, "data:image/") {
			return nil
		}
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(clean, "//") {
			return fmt.Errorf("external image url in %s breaks offline rendering", attrName)
		}
		return fmt.Errorf("unsupported non-embedded image reference in %s", attrName)
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(clean, "//") {
		if tag != "a" {
			return fmt.Errorf("external reference in %s breaks offline rendering", attrName)
		}
	}
	return nil
}

func validateSVGCSS(cssBytes []byte) error {
	ins := htmlkit.InspectCSS(cssBytes)
	if ins.HasImport {
		return errors.New("css @import is not allowed in svg")
	}
	if ins.HasFileURL {
		return errors.New("file:// url is not allowed in svg css")
	}
	for _, raw := range ins.URLs {
		clean := stripSVGURLControls(raw)
		lower := strings.ToLower(clean)
		if strings.HasPrefix(clean, "#") || strings.HasPrefix(lower, "data:image/") {
			continue
		}
		return fmt.Errorf("external or unsafe css url %q in svg", raw)
	}
	return nil
}

func stripSVGURLControls(raw string) string {
	trimmed := strings.TrimFunc(raw, func(r rune) bool {
		return r <= 0x20
	})
	if !strings.ContainsAny(trimmed, "\t\r\n") {
		return trimmed
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != '\t' && trimmed[i] != '\r' && trimmed[i] != '\n' {
			b.WriteByte(trimmed[i])
		}
	}
	return b.String()
}

func resolveSVGDimensions(rawWidth string, rawHeight string, rawViewBox string) (*SVGMetadata, error) {
	var hasVB bool
	var vbW, vbH float64
	var normVB string

	if rawViewBox != "" {
		fields := strings.FieldsFunc(rawViewBox, func(r rune) bool {
			return unicode.IsSpace(r) || r == ','
		})
		if len(fields) != 4 {
			return nil, fmt.Errorf("invalid svg viewBox %q", rawViewBox)
		}
		var nums [4]float64
		for i, f := range fields {
			v, err := strconv.ParseFloat(f, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, fmt.Errorf("invalid svg viewBox %q", rawViewBox)
			}
			nums[i] = v
		}
		if nums[2] <= 0 || nums[3] <= 0 {
			return nil, fmt.Errorf("svg viewBox dimensions must be positive: %q", rawViewBox)
		}
		hasVB = true
		vbW = nums[2]
		vbH = nums[3]
		normVB = strings.Join(fields, " ")
	}

	var w, h float64
	var hasW, hasH bool

	if rawWidth != "" {
		if strings.HasSuffix(rawWidth, "%") {
			if !hasVB {
				return nil, fmt.Errorf("percentage width %q requires valid viewBox", rawWidth)
			}
		} else {
			parsed, err := parseSVGLength(rawWidth)
			if err != nil {
				return nil, fmt.Errorf("invalid svg width %q: %w", rawWidth, err)
			}
			w = parsed
			hasW = true
		}
	}

	if rawHeight != "" {
		if strings.HasSuffix(rawHeight, "%") {
			if !hasVB {
				return nil, fmt.Errorf("percentage height %q requires valid viewBox", rawHeight)
			}
		} else {
			parsed, err := parseSVGLength(rawHeight)
			if err != nil {
				return nil, fmt.Errorf("invalid svg height %q: %w", rawHeight, err)
			}
			h = parsed
			hasH = true
		}
	}

	if hasW && hasH {
		return &SVGMetadata{Width: w, Height: h, ViewBox: normVB}, nil
	}
	if hasVB {
		if hasW && !hasH {
			return &SVGMetadata{Width: w, Height: w * vbH / vbW, ViewBox: normVB}, nil
		}
		if !hasW && hasH {
			return &SVGMetadata{Width: h * vbW / vbH, Height: h, ViewBox: normVB}, nil
		}
		return &SVGMetadata{Width: vbW, Height: vbH, ViewBox: normVB}, nil
	}

	return nil, errors.New("svg must define positive width and height or a valid viewBox")
}

func parseSVGLength(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	scale := 1.0
	switch {
	case strings.HasSuffix(s, "px"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "px"))
	case strings.HasSuffix(s, "pt"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "pt"))
		scale = 96.0 / 72.0
	case strings.HasSuffix(s, "pc"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "pc"))
		scale = 16.0
	case strings.HasSuffix(s, "in"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "in"))
		scale = 96.0
	case strings.HasSuffix(s, "cm"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "cm"))
		scale = 96.0 / 2.54
	case strings.HasSuffix(s, "mm"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "mm"))
		scale = 96.0 / 25.4
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, errors.New("expected positive finite length")
	}
	return v * scale, nil
}
