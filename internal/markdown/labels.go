package markdown

import (
	"fmt"
	"strings"
)

type Labels struct {
	Copied       string `json:"copied"`
	CopyAgentURL string `json:"copyAgentUrl"`
	CopyDoc      string `json:"copyDoc"`
	CopyFailed   string `json:"copyFailed"`
	Count        string `json:"count"`
	Download     string `json:"download"`
	Empty        string `json:"empty"`
	Search       string `json:"search"`
	Source       string `json:"source"`
}

func labelsForLang(lang string, documentCount int) Labels {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "zh") {
		return zhCNLabels(documentCount)
	}
	return Labels{
		Copied:       "Copied",
		CopyAgentURL: "Copy agent URL",
		CopyDoc:      "Copy Markdown",
		CopyFailed:   "Copy failed",
		Count:        fmt.Sprintf("%d documents", documentCount),
		Download:     "Download all",
		Empty:        "No matching documents",
		Search:       "Search documents",
		Source:       "Original",
	}
}
