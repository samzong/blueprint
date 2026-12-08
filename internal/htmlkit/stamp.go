package htmlkit

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

const (
	stampMetaPrefix      = `<meta name="blueprint:stamp" content="`
	stampMetaSuffix      = `">`
	stampCommentPrefix   = `<!--blueprint:stamp:`
	stampCommentSuffix   = `-->`
	outputsMetaPrefix    = `<meta name="blueprint:outputs" content="`
	outputsMetaSuffix    = `">`
)

func ComputeSourceHash(projectRoot string, files []string) (string, error) {
	rootReal, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", err
	}

	type hashedFile struct {
		rel     string
		content []byte
	}

	seen := make(map[string]struct{}, len(files))
	entries := make([]hashedFile, 0, len(files))

	for _, file := range files {
		candidate := file
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(rootReal, candidate)
		}
		canonical, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return "", err
		}
		if !insideDirectory(rootReal, canonical) {
			return "", fmt.Errorf("%s: source must stay inside project directory %s", file, rootReal)
		}
		rel, err := filepath.Rel(rootReal, canonical)
		if err != nil {
			return "", err
		}
		relSlash := filepath.ToSlash(rel)
		if _, ok := seen[relSlash]; ok {
			continue
		}
		seen[relSlash] = struct{}{}
		content, err := os.ReadFile(canonical)
		if err != nil {
			return "", err
		}
		entries = append(entries, hashedFile{rel: relSlash, content: content})
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].rel < entries[j].rel
	})

	h := sha256.New()
	for _, entry := range entries {
		h.Write([]byte(entry.rel))
		fmt.Fprintf(h, "\x00%d\x00", len(entry.content))
		h.Write(entry.content)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func SourceNewerThanEntry(files []string, entryPath string) (bool, error) {
	entryInfo, err := os.Stat(entryPath)
	if err != nil {
		return false, err
	}
	entryTime := entryInfo.ModTime()
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			return false, err
		}
		if info.ModTime().After(entryTime) {
			return true, nil
		}
	}
	return false, nil
}

func InjectOutputsMeta(htmlBytes []byte, outputs map[string]string) []byte {
	base := stripOutputsMeta(htmlBytes)
	if len(outputs) == 0 {
		return base
	}
	keys := make([]string, 0, len(outputs))
	for k := range outputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var payload bytes.Buffer
	for i, k := range keys {
		if i > 0 {
			payload.WriteByte(';')
		}
		payload.WriteString(k)
		payload.WriteByte('=')
		payload.WriteString(outputs[k])
	}
	tag := outputsMetaPrefix + payload.String() + outputsMetaSuffix
	if headClose := indexFold(base, "</head>"); headClose >= 0 {
		out := make([]byte, 0, len(base)+len(tag))
		out = append(out, base[:headClose]...)
		out = append(out, tag...)
		out = append(out, base[headClose:]...)
		return out
	}
	return base
}

func InspectOutputsMeta(htmlBytes []byte) map[string]string {
	idx := bytes.Index(htmlBytes, []byte(outputsMetaPrefix))
	if idx < 0 {
		return nil
	}
	valStart := idx + len(outputsMetaPrefix)
	relEnd := bytes.Index(htmlBytes[valStart:], []byte(outputsMetaSuffix))
	if relEnd < 0 {
		return nil
	}
	end := valStart + relEnd + len(outputsMetaSuffix)
	if headClose := indexFold(htmlBytes, "</head>"); headClose >= 0 && end > headClose {
		return nil
	}
	if bytes.Contains(htmlBytes[end:], []byte(outputsMetaPrefix)) {
		return nil
	}
	raw := string(htmlBytes[valStart : valStart+relEnd])
	if raw == "" {
		return nil
	}
	out := map[string]string{}
	for _, pair := range bytes.Split([]byte(raw), []byte{';'}) {
		eq := bytes.IndexByte(pair, '=')
		if eq <= 0 || eq+1 >= len(pair) {
			return nil
		}
		out[string(pair[:eq])] = string(pair[eq+1:])
	}
	return out
}

func stripOutputsMeta(b []byte) []byte {
	out := b
	for {
		idx := bytes.Index(out, []byte(outputsMetaPrefix))
		if idx < 0 {
			break
		}
		valStart := idx + len(outputsMetaPrefix)
		relEnd := bytes.Index(out[valStart:], []byte(outputsMetaSuffix))
		if relEnd < 0 {
			break
		}
		end := valStart + relEnd + len(outputsMetaSuffix)
		next := make([]byte, 0, len(out)-(end-idx))
		next = append(next, out[:idx]...)
		next = append(next, out[end:]...)
		out = next
	}
	return out
}

func InjectBuildStamp(htmlBytes []byte, preset string, sourceHash string) []byte {
	base := stripExistingStamps(htmlBytes)
	digest := computeStampDigest(preset, sourceHash, base, nil)
	payload := preset + ":" + sourceHash + ":" + digest

	if headClose := indexFold(base, "</head>"); headClose >= 0 {
		tag := stampMetaPrefix + payload + stampMetaSuffix
		out := make([]byte, 0, len(base)+len(tag))
		out = append(out, base[:headClose]...)
		out = append(out, tag...)
		out = append(out, base[headClose:]...)
		return out
	}

	if headOpen := indexFold(base, "<head"); headOpen >= 0 {
		if relEnd := bytes.IndexByte(base[headOpen:], '>'); relEnd >= 0 {
			insertAt := headOpen + relEnd + 1
			tag := stampMetaPrefix + payload + stampMetaSuffix
			out := make([]byte, 0, len(base)+len(tag))
			out = append(out, base[:insertAt]...)
			out = append(out, tag...)
			out = append(out, base[insertAt:]...)
			return out
		}
	}

	comment := stampCommentPrefix + payload + stampCommentSuffix
	out := make([]byte, 0, len(comment)+len(base))
	out = append(out, comment...)
	out = append(out, base...)
	return out
}

type StampInfo struct {
	Present    bool
	Preset     string
	SourceHash string
	Intact     bool
}

func InspectBuildStamp(htmlBytes []byte) StampInfo {
	if len(htmlBytes) == 0 {
		return StampInfo{}
	}

	start, end, payload, isMeta, ok := findSingleStamp(htmlBytes)
	if !ok {
		hasMarker := bytes.Contains(htmlBytes, []byte(stampMetaPrefix)) || bytes.Contains(htmlBytes, []byte(stampCommentPrefix))
		return StampInfo{Present: hasMarker}
	}

	if isMeta {
		if headClose := indexFold(htmlBytes, "</head>"); headClose >= 0 && end > headClose {
			return StampInfo{Present: true}
		}
	} else if start != 0 {
		return StampInfo{Present: true}
	}

	p, h, d, validParts := splitStampPayload(payload)
	if !validParts {
		return StampInfo{Present: true}
	}

	expectedDigest := computeStampDigest(p, h, htmlBytes[:start], htmlBytes[end:])
	intact := len(d) == len(expectedDigest) && subtle.ConstantTimeCompare([]byte(d), []byte(expectedDigest)) == 1
	return StampInfo{
		Present:    true,
		Preset:     p,
		SourceHash: h,
		Intact:     intact,
	}
}

func VerifyFastCheck(htmlBytes []byte, preset string, expectedSourceHash string) bool {
	if len(htmlBytes) == 0 || preset == "" || expectedSourceHash == "" {
		return false
	}

	info := InspectBuildStamp(htmlBytes)
	return info.Present && info.Intact && info.Preset == preset && info.SourceHash == expectedSourceHash
}

func computeStampDigest(preset string, sourceHash string, part1 []byte, part2 []byte) string {
	h := sha256.New()
	h.Write([]byte(preset))
	h.Write([]byte{0})
	h.Write([]byte(sourceHash))
	h.Write([]byte{0})
	h.Write(part1)
	if len(part2) > 0 {
		h.Write(part2)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func splitStampPayload(payload []byte) (string, string, string, bool) {
	firstColon := bytes.IndexByte(payload, ':')
	if firstColon <= 0 {
		return "", "", "", false
	}
	lastColon := bytes.LastIndexByte(payload, ':')
	if lastColon <= firstColon+1 || lastColon+1 >= len(payload) {
		return "", "", "", false
	}
	return string(payload[:firstColon]), string(payload[firstColon+1 : lastColon]), string(payload[lastColon+1:]), true
}

func findSingleStamp(b []byte) (int, int, []byte, bool, bool) {
	metaIdx := bytes.Index(b, []byte(stampMetaPrefix))
	commentIdx := bytes.Index(b, []byte(stampCommentPrefix))

	if metaIdx >= 0 && commentIdx >= 0 {
		return 0, 0, nil, false, false
	}
	if metaIdx >= 0 {
		valStart := metaIdx + len(stampMetaPrefix)
		relEnd := bytes.Index(b[valStart:], []byte(stampMetaSuffix))
		if relEnd < 0 {
			return 0, 0, nil, false, false
		}
		end := valStart + relEnd + len(stampMetaSuffix)
		if bytes.Contains(b[end:], []byte(stampMetaPrefix)) {
			return 0, 0, nil, false, false
		}
		return metaIdx, end, b[valStart : valStart+relEnd], true, true
	}
	if commentIdx >= 0 {
		valStart := commentIdx + len(stampCommentPrefix)
		relEnd := bytes.Index(b[valStart:], []byte(stampCommentSuffix))
		if relEnd < 0 {
			return 0, 0, nil, false, false
		}
		end := valStart + relEnd + len(stampCommentSuffix)
		if bytes.Contains(b[end:], []byte(stampCommentPrefix)) {
			return 0, 0, nil, false, false
		}
		return commentIdx, end, b[valStart : valStart+relEnd], false, true
	}
	return 0, 0, nil, false, false
}

func stripExistingStamps(b []byte) []byte {
	out := b
	for {
		idx := bytes.Index(out, []byte(stampMetaPrefix))
		if idx < 0 {
			break
		}
		valStart := idx + len(stampMetaPrefix)
		relEnd := bytes.Index(out[valStart:], []byte(stampMetaSuffix))
		if relEnd < 0 {
			break
		}
		end := valStart + relEnd + len(stampMetaSuffix)
		next := make([]byte, 0, len(out)-(end-idx))
		next = append(next, out[:idx]...)
		next = append(next, out[end:]...)
		out = next
	}
	for {
		idx := bytes.Index(out, []byte(stampCommentPrefix))
		if idx < 0 {
			break
		}
		valStart := idx + len(stampCommentPrefix)
		relEnd := bytes.Index(out[valStart:], []byte(stampCommentSuffix))
		if relEnd < 0 {
			break
		}
		end := valStart + relEnd + len(stampCommentSuffix)
		next := make([]byte, 0, len(out)-(end-idx))
		next = append(next, out[:idx]...)
		next = append(next, out[end:]...)
		out = next
	}
	return out
}

func indexFold(haystack []byte, needle string) int {
	n := len(needle)
	if n == 0 {
		return 0
	}
	if len(haystack) < n {
		return -1
	}
	firstLower := toASCIILower(needle[0])
	firstUpper := toASCIIUpper(needle[0])
	limit := len(haystack) - n
	for i := 0; i <= limit; i++ {
		c := haystack[i]
		if c != firstLower && c != firstUpper {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
			if toASCIILower(haystack[i+j]) != toASCIILower(needle[j]) {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}

func toASCIILower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func toASCIIUpper(c byte) byte {
	if c >= 'a' && c <= 'z' {
		return c - ('a' - 'A')
	}
	return c
}
