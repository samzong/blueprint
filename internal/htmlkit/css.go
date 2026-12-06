package htmlkit

import (
	"bytes"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
)

type CSSInspection struct {
	HasFileURL  bool
	HasImport   bool
	URLs        []string
	HiddenPaths []string
}

func InspectCSS(cssBytes []byte) CSSInspection {
	var ins CSSInspection
	if len(cssBytes) == 0 {
		return ins
	}

	var seenURL map[string]struct{}
	var seenHidden map[string]struct{}

	record := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		if IsFileURL(trimmed) {
			ins.HasFileURL = true
		}
		if seenURL == nil {
			seenURL = make(map[string]struct{})
		}
		if _, ok := seenURL[trimmed]; !ok {
			seenURL[trimmed] = struct{}{}
			ins.URLs = append(ins.URLs, trimmed)
		}
		if hasHiddenSegment(trimmed) {
			if seenHidden == nil {
				seenHidden = make(map[string]struct{})
			}
			if _, ok := seenHidden[trimmed]; !ok {
				seenHidden[trimmed] = struct{}{}
				ins.HiddenPaths = append(ins.HiddenPaths, trimmed)
			}
		}
	}

	l := css.NewLexer(parse.NewInputBytes(cssBytes[:len(cssBytes):len(cssBytes)]))
	expectImport := false
	inEscapedURL := false
	var imageSetDepths []int

	for {
		tt, data := l.Next()
		if tt == css.ErrorToken {
			break
		}
		switch tt {
		case css.CommentToken, css.WhitespaceToken:
			continue
		case css.AtKeywordToken:
			inEscapedURL = false
			if len(data) > 1 && strings.EqualFold(decodeCSSStringBytes(data[1:]), "import") {
				expectImport = true
				ins.HasImport = true
			} else {
				expectImport = false
			}
		case css.URLToken, css.BadURLToken:
			expectImport = false
			inEscapedURL = false
			if u := extractURLToken(data); u != "" {
				record(u)
			}
		case css.StringToken:
			inTopImageSet := len(imageSetDepths) > 0 && imageSetDepths[len(imageSetDepths)-1] == 1
			if expectImport || inEscapedURL || inTopImageSet {
				record(unquoteAndDecodeCSS(data))
			}
			expectImport = false
		case css.FunctionToken:
			expectImport = false
			name := ""
			if len(data) > 1 {
				name = decodeCSSStringBytes(data[:len(data)-1])
			}
			if strings.EqualFold(name, "image-set") || strings.EqualFold(name, "-webkit-image-set") {
				imageSetDepths = append(imageSetDepths, 1)
			} else {
				if len(imageSetDepths) > 0 {
					imageSetDepths[len(imageSetDepths)-1]++
				}
				if strings.EqualFold(name, "url") {
					inEscapedURL = true
				}
			}
		case css.LeftParenthesisToken:
			expectImport = false
			if len(imageSetDepths) > 0 {
				imageSetDepths[len(imageSetDepths)-1]++
			}
		case css.RightParenthesisToken:
			expectImport = false
			inEscapedURL = false
			if len(imageSetDepths) > 0 {
				imageSetDepths[len(imageSetDepths)-1]--
				if imageSetDepths[len(imageSetDepths)-1] <= 0 {
					imageSetDepths = imageSetDepths[:len(imageSetDepths)-1]
				}
			}
		default:
			expectImport = false
			inEscapedURL = false
		}
	}

	return ins
}

func extractURLToken(data []byte) string {
	idx := bytes.IndexByte(data, '(')
	if idx < 0 {
		return ""
	}
	inner := bytes.TrimSpace(data[idx+1:])
	if len(inner) > 0 && inner[len(inner)-1] == ')' {
		inner = bytes.TrimSpace(inner[:len(inner)-1])
	}
	if len(inner) == 0 {
		return ""
	}
	return unquoteAndDecodeCSS(inner)
}

func unquoteAndDecodeCSS(data []byte) string {
	if len(data) >= 2 && ((data[0] == '"' && data[len(data)-1] == '"') || (data[0] == '\'' && data[len(data)-1] == '\'')) {
		data = data[1 : len(data)-1]
	}
	return decodeCSSStringBytes(data)
}

func decodeCSSStringBytes(data []byte) string {
	if bytes.IndexByte(data, '\\') < 0 {
		return string(data)
	}
	var b strings.Builder
	b.Grow(len(data))
	for i := 0; i < len(data); {
		if data[i] != '\\' {
			r, size := utf8.DecodeRune(data[i:])
			b.WriteRune(r)
			i += size
			continue
		}
		if i+1 >= len(data) {
			b.WriteByte('\\')
			break
		}
		next := data[i+1]
		if isHexByte(next) {
			j := i + 1
			for j < len(data) && j-(i+1) < 6 && isHexByte(data[j]) {
				j++
			}
			code, err := strconv.ParseUint(string(data[i+1:j]), 16, 32)
			if j < len(data) {
				switch data[j] {
				case ' ', '\t', '\n', '\f':
					j++
				case '\r':
					j++
					if j < len(data) && data[j] == '\n' {
						j++
					}
				}
			}
			if err != nil || code == 0 || code > 0x10FFFF || (code >= 0xD800 && code <= 0xDFFF) {
				b.WriteRune('\uFFFD')
			} else {
				b.WriteRune(rune(code))
			}
			i = j
			continue
		}
		if next == '\r' && i+2 < len(data) && data[i+2] == '\n' {
			i += 3
			continue
		}
		if next == '\n' || next == '\r' || next == '\f' {
			i += 2
			continue
		}
		r, size := utf8.DecodeRune(data[i+1:])
		b.WriteRune(r)
		i += 1 + size
	}
	return b.String()
}

func isHexByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func stripURLControls(raw string) string {
	trimmed := strings.TrimFunc(raw, func(r rune) bool {
		return r <= 0x20
	})
	if !strings.ContainsAny(trimmed, "\t\r\n") {
		return trimmed
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for i := 0; i < len(trimmed); i++ {
		switch trimmed[i] {
		case '\t', '\r', '\n':
			continue
		default:
			b.WriteByte(trimmed[i])
		}
	}
	return b.String()
}

func IsFileURL(raw string) bool {
	clean := stripURLControls(raw)
	return len(clean) >= 5 && strings.EqualFold(clean[:5], "file:")
}

func hasURLScheme(clean string) bool {
	colon := strings.IndexByte(clean, ':')
	if colon <= 0 {
		return false
	}
	c0 := clean[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
		return false
	}
	for i := 1; i < colon; i++ {
		c := clean[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func isRelativeLocalAsset(raw string) bool {
	clean := stripURLControls(raw)
	if clean == "" || clean[0] == '#' || clean[0] == '?' || clean == "/" || strings.HasPrefix(clean, "//") || hasURLScheme(clean) {
		return false
	}
	parsed, err := url.Parse(clean)
	if err != nil {
		return false
	}
	return parsed.Scheme == "" && parsed.Host == "" && parsed.Path != "/"
}

func hasHiddenSegment(raw string) bool {
	if !isRelativeLocalAsset(raw) {
		return false
	}
	pathname := raw
	if idx := strings.IndexAny(pathname, "?#"); idx >= 0 {
		pathname = pathname[:idx]
	}
	if unescaped, err := url.PathUnescape(pathname); err == nil {
		pathname = unescaped
	}
	pathname = strings.ReplaceAll(pathname, "\\", "/")
	for _, seg := range strings.Split(pathname, "/") {
		if seg == ".blueprint" || seg == ".git" {
			return true
		}
	}
	return false
}
