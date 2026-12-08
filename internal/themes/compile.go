package themes

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
)

var inlineAssetMIMETypes = map[string]string{
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".avif":  "image/avif",
	".gif":   "image/gif",
	".woff2": "font/woff2",
}

func CompileAssets(theme *ValidatedTheme) (string, string, error) {
	if theme == nil {
		return "", "", nil
	}
	contents := make(map[string][]byte, len(theme.Files))
	for _, file := range theme.Files {
		contents[file.RelativePath] = file.Content
	}
	var cssParts []string
	if pal := strings.TrimSpace(PaletteTokenCSS(theme.Metadata.Palettes)); pal != "" {
		cssParts = append(cssParts, "@layer theme {\n"+pal+"\n}")
	}
	if rawCSS, ok := contents["assets/theme.css"]; ok {
		if err := validateAssetCSS("assets/theme.css", rawCSS, contents); err != nil {
			return "", "", err
		}
		inlinedCSS, err := inlineThemeAssetCSS("assets/theme.css", rawCSS, contents)
		if err != nil {
			return "", "", err
		}
		if trimmed := strings.TrimSpace(inlinedCSS); trimmed != "" {
			cssParts = append(cssParts, trimmed)
		}
	}
	var jsOut string
	if rawJS, ok := contents["assets/theme.js"]; ok {
		if !utf8.Valid(rawJS) || strings.Contains(strings.ToLower(string(rawJS)), "</script") {
			return "", "", fmt.Errorf("assets/theme.js: script must be UTF-8 without </script escapes")
		}
		jsOut = strings.TrimSpace(string(rawJS))
	}
	return strings.Join(cssParts, "\n"), jsOut, nil
}

func inlineThemeAssetCSS(name string, raw []byte, contents map[string][]byte) (string, error) {
	var out bytes.Buffer
	out.Grow(len(raw))
	l := css.NewLexer(parse.NewInputBytes(raw[:len(raw):len(raw)]))
	inEscapedURL := false
	var imageSetDepths []int

	for {
		tt, data := l.Next()
		if tt == css.ErrorToken {
			break
		}
		switch tt {
		case css.CommentToken, css.WhitespaceToken:
			out.Write(data)
		case css.BadURLToken:
			return "", fmt.Errorf("%s: invalid CSS url token", name)
		case css.URLToken:
			inEscapedURL = false
			rawRef := extractCSSURL(data)
			rewritten, changed, err := encodeThemeCSSAsset(name, rawRef, contents)
			if err != nil {
				return "", err
			}
			if changed {
				out.WriteString(`url("`)
				out.WriteString(rewritten)
				out.WriteString(`")`)
			} else {
				out.Write(data)
			}
		case css.StringToken:
			inTopImageSet := len(imageSetDepths) > 0 && imageSetDepths[len(imageSetDepths)-1] == 1
			if inEscapedURL || inTopImageSet {
				rawRef := unquoteCSSString(data)
				rewritten, changed, err := encodeThemeCSSAsset(name, rawRef, contents)
				if err != nil {
					return "", err
				}
				if changed {
					out.WriteByte('"')
					out.WriteString(rewritten)
					out.WriteByte('"')
				} else {
					out.Write(data)
				}
			} else {
				out.Write(data)
			}
		case css.FunctionToken:
			fnName := ""
			if len(data) > 1 {
				fnName = decodeCSSEscapes(data[:len(data)-1])
			}
			if strings.EqualFold(fnName, "image-set") || strings.EqualFold(fnName, "-webkit-image-set") {
				imageSetDepths = append(imageSetDepths, 1)
			} else {
				if len(imageSetDepths) > 0 {
					imageSetDepths[len(imageSetDepths)-1]++
				}
				if strings.EqualFold(fnName, "url") {
					inEscapedURL = true
				}
			}
			out.Write(data)
		case css.LeftParenthesisToken:
			if len(imageSetDepths) > 0 {
				imageSetDepths[len(imageSetDepths)-1]++
			}
			out.Write(data)
		case css.RightParenthesisToken:
			inEscapedURL = false
			if len(imageSetDepths) > 0 {
				imageSetDepths[len(imageSetDepths)-1]--
				if imageSetDepths[len(imageSetDepths)-1] <= 0 {
					imageSetDepths = imageSetDepths[:len(imageSetDepths)-1]
				}
			}
			out.Write(data)
		default:
			inEscapedURL = false
			out.Write(data)
		}
	}
	return out.String(), nil
}

func encodeThemeCSSAsset(name, rawRef string, contents map[string][]byte) (string, bool, error) {
	trimmed := strings.TrimSpace(rawRef)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		return "", false, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || strings.HasPrefix(trimmed, "/") || strings.ContainsAny(trimmed, "\\\x00\t\r\n") {
		return "", false, fmt.Errorf("%s: CSS URL %q must be a relative asset or fragment", name, rawRef)
	}
	if parsed.Path == "" && parsed.Fragment != "" {
		return "", false, nil
	}
	resolved := path.Join(path.Dir(name), parsed.Path)
	if !strings.HasPrefix(resolved, "assets/") {
		return "", false, fmt.Errorf("%s: CSS URL %q escapes assets/", name, rawRef)
	}
	assetBytes, exists := contents[resolved]
	if !exists {
		return "", false, fmt.Errorf("%s: CSS asset %q does not exist", name, resolved)
	}
	mimeType, ok := inlineAssetMIMETypes[strings.ToLower(path.Ext(resolved))]
	if !ok {
		return "", false, fmt.Errorf("%s: CSS asset %q has unsupported inline type", name, resolved)
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(assetBytes), true, nil
}

func extractCSSURL(data []byte) string {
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
	return unquoteCSSString(inner)
}

func unquoteCSSString(data []byte) string {
	if len(data) >= 2 && ((data[0] == '"' && data[len(data)-1] == '"') || (data[0] == '\'' && data[len(data)-1] == '\'')) {
		data = data[1 : len(data)-1]
	}
	return decodeCSSEscapes(data)
}

func decodeCSSEscapes(data []byte) string {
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
		if isCSSHexByte(next) {
			j := i + 1
			for j < len(data) && j-(i+1) < 6 && isCSSHexByte(data[j]) {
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

func isCSSHexByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
