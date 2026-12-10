package render

import (
	"time"

	"github.com/samzong/blueprint/internal/themes"
)

type Diagnostic struct {
	Code      string `json:"code"`
	Severity  string `json:"severity"`
	Message   string `json:"message"`
	Viewport  string `json:"viewport,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Locale    string `json:"locale,omitempty"`
	Slide     string `json:"slide,omitempty"`
	Document  string `json:"document,omitempty"`
	Selector  string `json:"selector,omitempty"`
	Actual    string `json:"actual,omitempty"`
	Threshold string `json:"threshold,omitempty"`
	URL       string `json:"url,omitempty"`
}

type UnverifiedItem struct {
	Scope    string `json:"scope"`
	Selector string `json:"selector,omitempty"`
	Sample   string `json:"sample,omitempty"`
	Reason   string `json:"reason"`
	Viewport string `json:"viewport,omitempty"`
	Mode     string `json:"mode,omitempty"`
}

type Result struct {
	Status              string           `json:"status"`
	Browser             string           `json:"browser,omitempty"`
	ThemeInvariants     string           `json:"themeInvariants,omitempty"`
	Diagnostics         []Diagnostic     `json:"diagnostics,omitempty"`
	Unverified          []UnverifiedItem `json:"unverified,omitempty"`
	SkippedExternalURLs []string         `json:"skippedExternalUrls,omitempty"`
}

type TargetSpec struct {
	Format           string
	RootDir          string
	AdditionalRoot   string
	EntryFile        string
	Theme            *themes.ValidatedTheme
	ThemeUnavailable string
	Timeout          time.Duration
}

type colorPair struct {
	Foreground string `json:"foreground"`
	Background string `json:"background"`
	Role       string `json:"role"`
	Selector   string `json:"selector"`
	Sample     string `json:"sample"`
	Count      int    `json:"count"`
}
