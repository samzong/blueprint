package diagram

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/llmskit"
	"github.com/samzong/blueprint/internal/svgkit"
	"github.com/samzong/blueprint/internal/workspace"
	xnethtml "golang.org/x/net/html"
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

type Source struct {
	Width  int
	Height int
	SVG    string
	Title  string
}

func CheckFile(ctx context.Context, svgPath string) (Source, error) {
	if err := checkContext(ctx); err != nil {
		return Source{}, err
	}
	absPath, err := filepath.Abs(svgPath)
	if err != nil {
		return Source{}, err
	}
	raw, err := readRegularHostFile(absPath)
	if err != nil {
		return Source{}, err
	}
	return ParseSource(raw, absPath)
}

func FindDirectorySVG(dir string) (string, error) {
	root, err := workspace.OpenSafeRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return "", err
	}
	var allSVGs []string
	var markedSVGs []string
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".svg") || strings.HasSuffix(lower, ".export.svg") {
			continue
		}
		info, lerr := root.Lstat(name)
		if lerr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			continue
		}
		allSVGs = append(allSVGs, name)
		data, rerr := workspace.ReadRegularFile(root, name, 4*1024*1024)
		if rerr == nil && bytes.Contains(data, []byte(sourceMarker)) {
			markedSVGs = append(markedSVGs, name)
		}
	}
	if len(allSVGs) == 0 {
		return "", fs.ErrNotExist
	}
	sort.Strings(allSVGs)
	sort.Strings(markedSVGs)
	if len(markedSVGs) == 1 {
		return markedSVGs[0], nil
	}
	if len(markedSVGs) > 1 {
		baseName := strings.ToLower(filepath.Base(filepath.Clean(dir))) + ".svg"
		for _, candidate := range markedSVGs {
			if strings.ToLower(candidate) == baseName {
				return candidate, nil
			}
		}
		for _, candidate := range markedSVGs {
			if strings.EqualFold(candidate, "diagram.svg") {
				return candidate, nil
			}
		}
		return "", fmt.Errorf("multiple SVG diagrams in %s; pass a specific .svg file", dir)
	}
	if len(allSVGs) == 1 {
		return allSVGs[0], nil
	}
	return "", fs.ErrNotExist
}

func RenderPreviewHTML(src Source) []byte {
	const viewerCSS = `*{box-sizing:border-box}html,body{margin:0;min-height:100%;background:#e9ebef;color:#171a21;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Inter,Helvetica,Arial,sans-serif}.diagram-shell{min-height:100vh;padding:24px}.diagram-toolbar{width:min(100%,1900px);margin:0 auto 14px;display:flex;align-items:center;justify-content:space-between;gap:16px}.diagram-meta{display:flex;align-items:center;gap:10px;min-width:0;font-size:13px;color:#4a515c}.diagram-meta strong{overflow:hidden;color:#171a21;text-overflow:ellipsis;white-space:nowrap}.diagram-actions{display:flex;gap:8px;flex-wrap:wrap}.diagram-actions button{appearance:none;border:1px solid #aeb4be;border-radius:7px;background:#fff;color:#171a21;font:600 13px/1 inherit;padding:10px 13px;cursor:pointer}.diagram-actions button:hover{border-color:#2347eb;color:#2347eb}.diagram-canvas{width:min(100%,1900px);margin:0 auto;background:#fff;box-shadow:0 18px 60px rgba(15,23,42,.12)}.diagram-canvas svg{display:block;width:100%;height:auto}@media(max-width:720px){.diagram-shell{padding:12px}.diagram-toolbar{align-items:flex-start;flex-direction:column}.diagram-actions{width:100%}.diagram-actions button{flex:1}}`
	llmsMD, err := llmskit.FromSVG(src.Title, []byte(src.SVG))
	if err != nil || strings.TrimSpace(llmsMD) == "" {
		llmsMD = "# " + src.Title + "\n"
	}
	llmsJSONBytes, _ := json.Marshal(llmsMD)
	llmsJSON := strings.ReplaceAll(strings.ReplaceAll(string(llmsJSONBytes), "\u2028", `\u2028`), "\u2029", `\u2029`)
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"UTF-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1.0\">\n<link rel=\"icon\" href=\"data:,\">\n<title>")
	b.WriteString(html.EscapeString(src.Title))
	b.WriteString("</title>\n<style>")
	b.WriteString(viewerCSS)
	b.WriteString("</style>\n</head>\n<body>\n<main class=\"diagram-shell\">\n  <div class=\"diagram-toolbar\">\n    <div class=\"diagram-meta\"><strong>")
	b.WriteString(html.EscapeString(src.Title))
	b.WriteString("</strong><span>")
	b.WriteString(fmt.Sprintf("%d × %d", src.Width, src.Height))
	b.WriteString("</span></div>\n    <div class=\"diagram-actions\"><button type=\"button\" data-copy=\"llms\">Copy for AI</button><button type=\"button\" data-download=\"svg\">Download SVG</button><button type=\"button\" data-download=\"png\">Download PNG</button></div>\n  </div>\n  <div class=\"diagram-canvas\">")
	b.WriteString(src.SVG)
	b.WriteString("</div>\n</main>\n<script>\n")
	b.WriteString(fmt.Sprintf(`const diagram=document.querySelector("[%s]");const llmsMarkdown=%s;const source=()=>new XMLSerializer().serializeToString(diagram);const save=(blob,name)=>{const link=document.createElement("a");link.href=URL.createObjectURL(blob);link.download=name;link.click();setTimeout(()=>URL.revokeObjectURL(link.href),0)};const copyBtn=document.querySelector('[data-copy="llms"]');if(copyBtn){copyBtn.addEventListener("click",async()=>{let ok=false;if(navigator.clipboard&&navigator.clipboard.writeText){try{await navigator.clipboard.writeText(llmsMarkdown);ok=true}catch{}}if(!ok){const ta=document.createElement("textarea");ta.value=llmsMarkdown;ta.setAttribute("readonly","");ta.style.cssText="position:fixed;left:-9999px;top:0;opacity:0";document.body.appendChild(ta);ta.focus({preventScroll:true});ta.select();try{ok=document.execCommand("copy")}catch{}ta.remove()}copyBtn.textContent=ok?"Copied!":"Copy failed";setTimeout(()=>{copyBtn.textContent="Copy for AI"},1500)})}document.querySelector('[data-download="svg"]').addEventListener("click",()=>save(new Blob([source()],{type:"image/svg+xml"}),"diagram.svg"));document.querySelector('[data-download="png"]').addEventListener("click",()=>{const image=new Image();const url=URL.createObjectURL(new Blob([source()],{type:"image/svg+xml"}));image.onload=()=>{const canvas=document.createElement("canvas");canvas.width=%d;canvas.height=%d;canvas.getContext("2d").drawImage(image,0,0);canvas.toBlob(blob=>{URL.revokeObjectURL(url);if(blob)save(blob,"diagram.png")},"image/png")};image.src=url});`, sourceMarker, llmsJSON, src.Width, src.Height))
	b.WriteString("\n</script>\n</body>\n</html>\n")
	return []byte(b.String())
}

func ParseSource(raw []byte, filename string) (Source, error) {
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	cleaned := strings.TrimSpace(xmlDeclPattern.ReplaceAllString(string(trimmed), ""))
	if cleaned == "" {
		return Source{}, fmt.Errorf("%s: expected exactly one root <svg> element", filename)
	}
	if strings.Contains(cleaned, "<![CDATA[") {
		return Source{}, fmt.Errorf("%s: CDATA sections are not allowed in SVG", filename)
	}

	if _, err := svgkit.ValidateSVG([]byte(cleaned)); err != nil {
		return Source{}, fmt.Errorf("%s: %w", filename, err)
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
			return Source{}, fmt.Errorf("%s: invalid SVG XML: %w", filename, err)
		}

		switch t := tok.(type) {
		case xml.ProcInst, xml.Directive:
			return Source{}, fmt.Errorf("%s: XML directives and processing instructions are not allowed in SVG", filename)
		case xml.StartElement:
			lower := strings.ToLower(t.Name.Local)
			if !rootSeen {
				if lower != "svg" {
					return Source{}, fmt.Errorf("%s: expected exactly one root <svg> element", filename)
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
					return Source{}, fmt.Errorf("%s: root SVG must declare xmlns=\"http://www.w3.org/2000/svg\"", filename)
				}
				if !hasMarker {
					return Source{}, fmt.Errorf("%s: root SVG must declare %s=\"true\"", filename, sourceMarker)
				}
				if hasWidth || hasHeight {
					return Source{}, fmt.Errorf("%s: root SVG dimensions must come from viewBox, not width or height", filename)
				}
				w, h, err := parsePositiveIntegerViewBox(rawViewBox, filename)
				if err != nil {
					return Source{}, err
				}
				width, height = w, h
			} else {
				if len(stack) == 0 {
					return Source{}, fmt.Errorf("%s: expected exactly one root <svg> element", filename)
				}
				if lower == "svg" {
					return Source{}, fmt.Errorf("%s: nested SVG elements are not supported", filename)
				}
			}

			if _, forbidden := forbiddenElements[lower]; forbidden {
				return Source{}, fmt.Errorf("%s: unsafe <%s> element", filename, t.Name.Local)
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
					return Source{}, fmt.Errorf("%s: unsafe event handler attribute %s", filename, name)
				}
				if nameLower == "id" {
					if _, dup := ids[val]; dup {
						return Source{}, fmt.Errorf("%s: duplicate SVG id %q", filename, val)
					}
					ids[val] = struct{}{}
				}
				if nameLower == "href" || nameLower == "xlink:href" || nameLower == "src" {
					safeFragment := strings.HasPrefix(val, "#")
					safeImage := lower == "image" && dataImagePattern.MatchString(val)
					if !safeFragment && !safeImage {
						return Source{}, fmt.Errorf("%s: external SVG reference in %s", filename, name)
					}
				}
				if nameLower == "style" {
					if err := assertInlineSVGCSS(attr.Value, filename, "attribute "+name); err != nil {
						return Source{}, err
					}
				}
			}

		case xml.EndElement:
			if len(stack) == 0 {
				return Source{}, fmt.Errorf("%s: unexpected closing tag", filename)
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
					return Source{}, err
				}
				styleBuf.Reset()
			}

		case xml.CharData:
			if len(stack) == 0 && len(bytes.TrimSpace(t)) > 0 {
				return Source{}, fmt.Errorf("%s: expected exactly one root <svg> element", filename)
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
		return Source{}, fmt.Errorf("%s: SVG must contain a non-empty <title>", filename)
	}
	if desc == "" {
		return Source{}, fmt.Errorf("%s: SVG must contain a non-empty <desc>", filename)
	}
	if err := verifyHTML5SVGFragment(cleaned, filename); err != nil {
		return Source{}, err
	}

	return Source{
		Width:  width,
		Height: height,
		SVG:    cleaned,
		Title:  title,
	}, nil
}

func verifyHTML5SVGFragment(svg string, filename string) error {
	z := xnethtml.NewTokenizer(strings.NewReader(svg))
	for {
		tt := z.Next()
		if tt == xnethtml.ErrorToken {
			if err := z.Err(); err != nil && err != io.EOF {
				return fmt.Errorf("%s: invalid HTML5 SVG fragment: %w", filename, err)
			}
			return nil
		}
		if tt == xnethtml.StartTagToken || tt == xnethtml.SelfClosingTagToken {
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

func extractDiagramSVG(htmlBytes []byte, filename string) ([]byte, error) {
	z := xnethtml.NewTokenizer(bytes.NewReader(htmlBytes))
	var captured [][]byte
	var current bytes.Buffer
	depth := 0
	capturing := false

	for {
		tt := z.Next()
		if tt == xnethtml.ErrorToken {
			break
		}
		raw := z.Raw()
		switch tt {
		case xnethtml.StartTagToken:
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
		case xnethtml.SelfClosingTagToken:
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
		case xnethtml.EndTagToken:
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

func readRegularHostFile(targetPath string) ([]byte, error) {
	dir := filepath.Dir(targetPath)
	root, err := workspace.OpenSafeRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return workspace.ReadRegularFile(root, filepath.Base(targetPath), 0)
}

func checkContext(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}
