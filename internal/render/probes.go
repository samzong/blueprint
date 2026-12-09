package render

import _ "embed"

//go:embed probe_dom.js
var probeDOMScript string

//go:embed probe_svg.js
var probeSVGScript string

//go:embed probe_theme.js
var probeThemeScript string

type controlIssue struct {
	Selector string `json:"selector"`
	Tag      string `json:"tag"`
	ID       string `json:"id"`
	Role     string `json:"role"`
	Type     string `json:"type"`
	Text     string `json:"text"`
}

type duplicateIDIssue struct {
	ID       string `json:"id"`
	Selector string `json:"selector"`
}

type overflowCulprit struct {
	Selector string `json:"selector"`
	Right    int    `json:"right"`
}

type collapsedLandmark struct {
	Selector string  `json:"selector"`
	Height   float64 `json:"height"`
}

type typographyStats struct {
	BodyFontSize          float64  `json:"bodyFontSize"`
	H1FontSize            *float64 `json:"h1FontSize"`
	H2FontSize            *float64 `json:"h2FontSize"`
	DistinctFontSizeCount int      `json:"distinctFontSizeCount"`
}

type missingLandmark struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Missing string `json:"missing"`
}

type gapMeasurement struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	Axis     string   `json:"axis"`
	Measured float64  `json:"measured"`
	MinPx    float64  `json:"minPx"`
	MaxPx    *float64 `json:"maxPx"`
}

type forbiddenMatch struct {
	Rule     string `json:"rule"`
	Selector string `json:"selector"`
}

type themeChecksResult struct {
	MissingLandmarks []missingLandmark `json:"missingLandmarks"`
	GapResults       []gapMeasurement  `json:"gapResults"`
	ForbiddenMatches []forbiddenMatch  `json:"forbiddenMatches"`
	MissingRequired  []string          `json:"missingRequired"`
}

type probeUnresolved struct {
	Selector string   `json:"selector"`
	Sample   string   `json:"sample"`
	Reasons  []string `json:"reasons"`
}

type themeProbeOutput struct {
	MissingThemeTokens []string          `json:"missingThemeTokens"`
	ThemeChecks        themeChecksResult `json:"themeChecks"`
	SupportsDarkMedia  bool              `json:"supportsDarkMedia"`
}

type domProbeOutput struct {
	Viewport           int                 `json:"viewport"`
	PageWidth          int                 `json:"pageWidth"`
	Overflows          bool                `json:"overflows"`
	OverflowCulprit    *overflowCulprit    `json:"overflowCulprit"`
	DuplicateIDs       []duplicateIDIssue  `json:"duplicateIds"`
	UnnamedControls    []controlIssue      `json:"unnamedControls"`
	UnlabeledInputs    []controlIssue      `json:"unlabeledInputs"`
	Typography         typographyStats     `json:"typography"`
	CollapsedLandmarks []collapsedLandmark `json:"collapsedLandmarks"`
	SupportsDarkMedia  bool                `json:"supportsDarkMedia"`
	Pairs              []colorPair         `json:"pairs"`
	Unresolved         []probeUnresolved   `json:"unresolved"`
}

type svgOverflowItem struct {
	Selector string `json:"selector"`
	Label    string `json:"label"`
	Clipped  bool   `json:"clipped"`
}

type svgOverlapItem struct {
	Selector      string `json:"selector"`
	OtherSelector string `json:"otherSelector"`
	First         string `json:"first"`
	Second        string `json:"second"`
}

type svgCheckEntry struct {
	Selector     string            `json:"selector"`
	ViewBoxWidth float64           `json:"viewBoxWidth"`
	IsDiagram    bool              `json:"isDiagram"`
	MinScale     *float64          `json:"minScale"`
	MaxScale     *float64          `json:"maxScale"`
	SVGOverflows []svgOverflowItem `json:"svgOverflows"`
	TextOverlaps []svgOverlapItem  `json:"textOverlaps"`
}

type svgProbeOutput struct {
	SVGChecks  []svgCheckEntry   `json:"svgChecks"`
	Pairs      []colorPair       `json:"pairs"`
	Unresolved []probeUnresolved `json:"unresolved"`
}

type slideStageMeasure struct {
	Ready       bool    `json:"ready"`
	StageWidth  float64 `json:"stageWidth"`
	StageHeight float64 `json:"stageHeight"`
	ScrollW     float64 `json:"scrollWidth"`
	ScrollH     float64 `json:"scrollHeight"`
	MaxRight    float64 `json:"maxRight"`
	MaxBottom   float64 `json:"maxBottom"`
	Selector    string  `json:"selector"`
	OverflowX   bool    `json:"overflowX"`
	OverflowY   bool    `json:"overflowY"`
}
