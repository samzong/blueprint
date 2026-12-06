package progress

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/language"
)

var (
	idSlugPattern       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)
	isoTimestampPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$`)
)

var validTaskStatuses = map[string]struct{}{
	"on_track": {},
	"at_risk":  {},
	"blocked":  {},
	"done":     {},
}

var validItemStatuses = map[string]struct{}{
	"done":    {},
	"active":  {},
	"next":    {},
	"blocked": {},
	"dropped": {},
}

type progressConfig struct {
	Title     string
	Lang      string
	Goal      string
	UpdatedAt string
	Status    string
	Decisions []viewDecision
	Phases    []progressPhase
}

type progressPhase struct {
	ID    string
	Title string
	Items []viewItem
}

func parseProgress(raw []byte, filename string) (progressConfig, error) {
	fields, err := parseJSONObject(raw, filename)
	if err != nil {
		return progressConfig{}, err
	}

	ids := make(map[string]struct{})
	parseID := func(obj map[string]json.RawMessage) (string, error) {
		val, err := requiredJSONString(obj, "id", filename)
		if err != nil {
			return "", fmt.Errorf("%s: id must be a unique slug across phases and items", filename)
		}
		if val != strings.TrimSpace(val) || !idSlugPattern.MatchString(val) {
			return "", fmt.Errorf("%s: id must be a unique slug across phases and items", filename)
		}
		if _, dup := ids[val]; dup {
			return "", fmt.Errorf("%s: id must be a unique slug across phases and items", filename)
		}
		ids[val] = struct{}{}
		return val, nil
	}

	title, err := requiredJSONString(fields, "title", filename)
	if err != nil {
		return progressConfig{}, err
	}
	lang, err := parseLanguage(fields, filename)
	if err != nil {
		return progressConfig{}, err
	}
	goal, err := requiredJSONString(fields, "goal", filename)
	if err != nil {
		return progressConfig{}, err
	}
	updatedAt, err := requiredJSONString(fields, "updated_at", filename)
	if err != nil {
		return progressConfig{}, err
	}
	if updatedAt != strings.TrimSpace(updatedAt) || !isoTimestampPattern.MatchString(updatedAt) {
		return progressConfig{}, fmt.Errorf("%s: updated_at must be an ISO timestamp with a timezone", filename)
	}
	if _, err := time.Parse(time.RFC3339Nano, updatedAt); err != nil {
		return progressConfig{}, fmt.Errorf("%s: updated_at must be an ISO timestamp with a timezone", filename)
	}

	status, err := parseEnum(fields, "status", validTaskStatuses, filename)
	if err != nil {
		return progressConfig{}, err
	}

	var decisions []viewDecision
	if rawDecisions, exists := fields["decisions"]; exists {
		arr, err := parseJSONArray(rawDecisions, filename)
		if err != nil {
			return progressConfig{}, err
		}
		for _, entry := range arr {
			dObj, err := parseJSONObject(entry, filename)
			if err != nil {
				return progressConfig{}, err
			}
			question, err := requiredJSONString(dObj, "question", filename)
			if err != nil {
				return progressConfig{}, err
			}
			contextStr, err := requiredJSONString(dObj, "context", filename)
			if err != nil {
				return progressConfig{}, err
			}
			recommendation, err := requiredJSONString(dObj, "recommendation", filename)
			if err != nil {
				return progressConfig{}, err
			}
			links, err := parseLinks(dObj["links"], filename)
			if err != nil {
				return progressConfig{}, err
			}
			decisions = append(decisions, viewDecision{
				Question:       question,
				Context:        contextStr,
				Recommendation: recommendation,
				Links:          links,
			})
		}
	}

	rawPhases, exists := fields["phases"]
	if !exists {
		return progressConfig{}, fmt.Errorf("%s: expected an array for phases", filename)
	}
	phaseArray, err := parseJSONArray(rawPhases, filename)
	if err != nil {
		return progressConfig{}, err
	}

	var phases []progressPhase
	for _, entry := range phaseArray {
		pObj, err := parseJSONObject(entry, filename)
		if err != nil {
			return progressConfig{}, err
		}
		pID, err := parseID(pObj)
		if err != nil {
			return progressConfig{}, err
		}
		pTitle, err := requiredJSONString(pObj, "title", filename)
		if err != nil {
			return progressConfig{}, err
		}
		rawItems, hasItems := pObj["items"]
		if !hasItems {
			return progressConfig{}, fmt.Errorf("%s: expected an array for items", filename)
		}
		itemArray, err := parseJSONArray(rawItems, filename)
		if err != nil {
			return progressConfig{}, err
		}

		var items []viewItem
		for _, rawItem := range itemArray {
			iObj, err := parseJSONObject(rawItem, filename)
			if err != nil {
				return progressConfig{}, err
			}
			iID, err := parseID(iObj)
			if err != nil {
				return progressConfig{}, err
			}
			iTitle, err := requiredJSONString(iObj, "title", filename)
			if err != nil {
				return progressConfig{}, err
			}
			iStatus, err := parseEnum(iObj, "status", validItemStatuses, filename)
			if err != nil {
				return progressConfig{}, err
			}
			iResult, err := requiredJSONString(iObj, "result", filename)
			if err != nil {
				return progressConfig{}, err
			}
			iLinks, err := parseLinks(iObj["links"], filename)
			if err != nil {
				return progressConfig{}, err
			}
			var session string
			if _, hasSession := iObj["session"]; hasSession {
				session, err = parseSafeURLField(iObj, "session", filename)
				if err != nil {
					return progressConfig{}, err
				}
			}
			items = append(items, viewItem{
				ID:      iID,
				Title:   iTitle,
				Status:  iStatus,
				Result:  iResult,
				Links:   iLinks,
				Session: session,
			})
		}

		phases = append(phases, progressPhase{
			ID:    pID,
			Title: pTitle,
			Items: items,
		})
	}

	return progressConfig{
		Title:     title,
		Lang:      lang,
		Goal:      goal,
		UpdatedAt: updatedAt,
		Status:    status,
		Decisions: decisions,
		Phases:    phases,
	}, nil
}

func parseJSONObject(raw []byte, filename string) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if !utf8.Valid(raw) || len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, fmt.Errorf("%s: expected an object", filename)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("%s: expected an object: %w", filename, err)
	}
	return fields, nil
}

func parseJSONArray(raw []byte, filename string) ([]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, fmt.Errorf("%s: expected an array", filename)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("%s: expected an array: %w", filename, err)
	}
	return items, nil
}

func requiredJSONString(fields map[string]json.RawMessage, field string, filename string) (string, error) {
	raw, exists := fields[field]
	if !exists {
		return "", fmt.Errorf("%s: %s must be a non-empty string", filename, field)
	}
	var val string
	if err := json.Unmarshal(raw, &val); err != nil || strings.TrimSpace(val) == "" {
		return "", fmt.Errorf("%s: %s must be a non-empty string", filename, field)
	}
	return val, nil
}

func parseLanguage(fields map[string]json.RawMessage, filename string) (string, error) {
	raw, exists := fields["lang"]
	if !exists {
		return "en", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("%s: lang must be a valid language tag", filename)
	}
	if _, err := language.Parse(s); err != nil {
		return "", fmt.Errorf("%s: lang must be a valid language tag", filename)
	}
	return s, nil
}

func parseEnum(fields map[string]json.RawMessage, field string, allowed map[string]struct{}, filename string) (string, error) {
	val, err := requiredJSONString(fields, field, filename)
	if err != nil {
		return "", err
	}
	if _, ok := allowed[val]; !ok {
		return "", fmt.Errorf("%s: invalid %s", filename, field)
	}
	return val, nil
}

func parseSafeURLField(fields map[string]json.RawMessage, field string, filename string) (string, error) {
	val, err := requiredJSONString(fields, field, filename)
	if err != nil {
		return "", fmt.Errorf("%s: %s must be an HTTP, HTTPS, or Lody URL", filename, field)
	}
	if strings.ContainsAny(val, " \t\r\n") {
		return "", fmt.Errorf("%s: %s must be an HTTP, HTTPS, or Lody URL", filename, field)
	}
	parsed, err := url.Parse(val)
	if err != nil {
		return "", fmt.Errorf("%s: %s must be an HTTP, HTTPS, or Lody URL", filename, field)
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "http", "https":
		if parsed.Host == "" {
			return "", fmt.Errorf("%s: %s must be an HTTP, HTTPS, or Lody URL", filename, field)
		}
	case "lody":
		if !strings.HasPrefix(strings.ToLower(val), "lody://") || (parsed.Host == "" && parsed.Path == "") {
			return "", fmt.Errorf("%s: %s must be an HTTP, HTTPS, or Lody URL", filename, field)
		}
	default:
		return "", fmt.Errorf("%s: %s must be an HTTP, HTTPS, or Lody URL", filename, field)
	}
	return val, nil
}

func parseLinks(raw json.RawMessage, filename string) ([]viewLink, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	arr, err := parseJSONArray(raw, filename)
	if err != nil {
		return nil, err
	}
	links := make([]viewLink, 0, len(arr))
	for _, entry := range arr {
		obj, err := parseJSONObject(entry, filename)
		if err != nil {
			return nil, err
		}
		label, err := requiredJSONString(obj, "label", filename)
		if err != nil {
			return nil, err
		}
		u, err := parseSafeURLField(obj, "url", filename)
		if err != nil {
			return nil, err
		}
		links = append(links, viewLink{Label: label, URL: u})
	}
	return links, nil
}
