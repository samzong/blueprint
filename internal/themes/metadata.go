package themes

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samzong/blueprint/internal/workspace"
)

func ParseMetadata(themeJSON, markdown []byte) (ThemeMetadata, error) {
	var metadata ThemeMetadata
	if len(markdown) > maxMetadataBytes || !utf8.Valid(markdown) {
		return metadata, fmt.Errorf("THEME.md must contain UTF-8 text, at most 256 KiB")
	}
	frontmatter, body, err := themeFrontmatter(string(markdown))
	if err != nil {
		return metadata, err
	}
	if strings.TrimSpace(body) == "" {
		return metadata, fmt.Errorf("THEME.md must contain a non-empty body after frontmatter")
	}
	if themeJSON != nil {
		metadata, err = parseMetadata(themeJSON)
		if err != nil {
			return metadata, err
		}
	}
	var fields map[string]json.RawMessage
	if themeJSON != nil {
		_ = json.Unmarshal(themeJSON, &fields)
	}
	if strings.TrimSpace(metadata.Description) == "" {
		metadata.Description = frontmatter["description"]
		if fields["description"] != nil && strings.TrimSpace(metadata.Description) == "" {
			return metadata, fmt.Errorf("theme.json: description must not be empty without a THEME.md fallback")
		}
	}
	if metadata.Version == "" {
		metadata.Version = frontmatter["version"]
	}
	if metadata.ID == "" {
		metadata.ID = frontmatter["id"]
	}
	if metadata.ID != "" {
		if err := AssertValidThemeID(metadata.ID); err != nil {
			return metadata, err
		}
	}
	if metadata.Version != "" && !workspace.IsValidSemVer(metadata.Version) {
		return metadata, fmt.Errorf("theme version must follow SemVer 2.0.0")
	}
	if rawInv, exists := frontmatter["invariants"]; exists {
		inv, err := parseThemeInvariants(rawInv)
		if err != nil {
			return metadata, fmt.Errorf("THEME.md: %w", err)
		}
		metadata.Invariants = inv
	}
	return metadata, nil
}

func themeFrontmatter(markdown string) (map[string]string, string, error) {
	fields := map[string]string{}
	text := strings.ReplaceAll(markdown, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return fields, markdown, nil
	}
	lines := strings.Split(text, "\n")
	end := 1
	for end < len(lines) && lines[end] != "---" {
		end++
	}
	if end == len(lines) {
		return nil, "", fmt.Errorf("THEME.md: frontmatter requires a closing --- line")
	}
	for i := 1; i < end; i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != key {
			continue
		}
		if key != "id" && key != "version" && key != "description" && key != "invariants" {
			continue
		}
		if _, duplicate := fields[key]; duplicate {
			return nil, "", fmt.Errorf("THEME.md: duplicate frontmatter field %s", key)
		}
		value = strings.TrimSpace(value)
		if key == "invariants" {
			if value == "|" || value == "|-" || value == ">" || value == ">-" || value == "" {
				var block []string
				for i+1 < end && (strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t") || lines[i+1] == "") {
					i++
					block = append(block, lines[i])
				}
				value = strings.TrimSpace(strings.Join(block, "\n"))
			} else if strings.HasPrefix(value, "{") && !strings.HasSuffix(value, "}") {
				block := []string{value}
				for i+1 < end && (strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t") || strings.HasPrefix(strings.TrimSpace(lines[i+1]), "}")) {
					i++
					block = append(block, lines[i])
				}
				value = strings.TrimSpace(strings.Join(block, "\n"))
			}
			fields[key] = value
			continue
		}
		if value == "|" || value == ">" || value == "|-" || value == ">-" {
			var block []string
			for i+1 < end && (strings.HasPrefix(lines[i+1], " ") || lines[i+1] == "") {
				i++
				block = append(block, strings.TrimSpace(lines[i]))
			}
			separator := "\n"
			if strings.HasPrefix(value, ">") {
				separator = " "
			}
			value = strings.TrimSpace(strings.Join(block, separator))
		} else {
			var err error
			value, err = frontmatterScalar(value)
			if err != nil {
				return nil, "", fmt.Errorf("THEME.md: %s: %w", key, err)
			}
		}
		if key == "version" && !workspace.IsValidSemVer(value) {
			return nil, "", fmt.Errorf("THEME.md: version must follow SemVer 2.0.0")
		}
		if key == "id" && !IsValidThemeID(value) {
			return nil, "", fmt.Errorf("THEME.md: invalid theme id")
		}
		fields[key] = value
	}
	return fields, strings.Join(lines[end+1:], "\n"), nil
}

func frontmatterScalar(value string) (string, error) {
	if strings.HasPrefix(value, `"`) {
		for i := 1; i < len(value); i++ {
			if value[i] == '\\' {
				i++
				continue
			}
			if value[i] == '"' {
				tail := strings.TrimSpace(value[i+1:])
				if tail != "" && !strings.HasPrefix(tail, "#") {
					break
				}
				return strconv.Unquote(value[:i+1])
			}
		}
		return "", fmt.Errorf("invalid quoted scalar")
	}
	if strings.HasPrefix(value, "'") {
		var out strings.Builder
		for i := 1; i < len(value); i++ {
			if value[i] != '\'' {
				out.WriteByte(value[i])
				continue
			}
			if i+1 < len(value) && value[i+1] == '\'' {
				out.WriteByte('\'')
				i++
				continue
			}
			tail := strings.TrimSpace(value[i+1:])
			if tail == "" || strings.HasPrefix(tail, "#") {
				return out.String(), nil
			}
			break
		}
		return "", fmt.Errorf("invalid quoted scalar")
	}
	if (value != "" && strings.ContainsAny(value[:1], "{[&*!|>")) || value == "null" || value == "~" {
		return "", fmt.Errorf("expected a text scalar")
	}
	if before, _, ok := strings.Cut(value, " #"); ok {
		value = before
	}
	return strings.TrimSpace(value), nil
}
