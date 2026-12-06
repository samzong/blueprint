package palette

import (
	"encoding/hex"
	"fmt"
	"math"
)

type Mode string
type Kind string
type RGB [3]float64

const (
	Light       Mode = "light"
	Dark        Mode = "dark"
	Categorical Kind = "categorical"
	Sequential  Kind = "sequential"
	Diverging   Kind = "diverging"
	Status      Kind = "status"
	Mark        Kind = "mark"
	Text        Kind = "text"
)

type Policy struct {
	Version       int     `json:"version"`
	Distance      float64 `json:"distance"`
	LightnessStep float64 `json:"lightnessStep"`
	MarkContrast  float64 `json:"markContrast"`
	TextContrast  float64 `json:"textContrast"`
}

type Sample struct {
	Color    string  `json:"color"`
	L        float64 `json:"L"`
	C        float64 `json:"C"`
	H        float64 `json:"h"`
	Contrast float64 `json:"contrast"`
}

type Pair struct {
	Left     int     `json:"left"`
	Right    int     `json:"right"`
	Vision   string  `json:"vision"`
	Distance float64 `json:"distance"`
}

type Report struct {
	Pass     bool     `json:"pass"`
	Mode     Mode     `json:"mode"`
	Kind     Kind     `json:"kind"`
	Surface  string   `json:"surface"`
	Policy   Policy   `json:"policy"`
	Model    string   `json:"model"`
	Scope    string   `json:"scope"`
	Samples  []Sample `json:"samples"`
	Pairs    []Pair   `json:"pairs"`
	Failures []string `json:"failures"`
}

func ParseHex(value string) (RGB, error) {
	if len(value) != 4 && len(value) != 7 || len(value) == 0 || value[0] != '#' {
		return RGB{}, fmt.Errorf("expected opaque sRGB hex (#RGB or #RRGGBB)")
	}
	encoded := value[1:]
	if len(encoded) == 3 {
		encoded = string([]byte{encoded[0], encoded[0], encoded[1], encoded[1], encoded[2], encoded[2]})
	}
	data, err := hex.DecodeString(encoded)
	if err != nil {
		return RGB{}, fmt.Errorf("expected opaque sRGB hex (#RGB or #RRGGBB)")
	}
	return RGB{float64(data[0]) / 255, float64(data[1]) / 255, float64(data[2]) / 255}, nil
}

func Linearize(rgb RGB) RGB {
	for i, value := range rgb {
		if value <= 0.04045 {
			rgb[i] = value / 12.92
		} else {
			rgb[i] = math.Pow((value+0.055)/1.055, 2.4)
		}
	}
	return rgb
}

func OKLab(rgb RGB) RGB {
	r, g, b := rgb[0], rgb[1], rgb[2]
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return RGB{0.2104542553*l + 0.793617785*m - 0.0040720468*s, 1.9779984951*l - 2.428592205*m + 0.4505937099*s, 0.0259040371*l + 0.7827717662*m - 0.808675766*s}
}

func Contrast(left, right RGB) float64 {
	a := 0.2126*left[0] + 0.7152*left[1] + 0.0722*left[2]
	b := 0.2126*right[0] + 0.7152*right[1] + 0.0722*right[2]
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}

func Simulate(rgb RGB, matrix [3]RGB) RGB {
	var out RGB
	for i, row := range matrix {
		out[i] = min(1, max(0, row[0]*rgb[0]+row[1]*rgb[1]+row[2]*rgb[2]))
	}
	return out
}

func visionMatrix(vision string) [3]RGB {
	switch vision {
	case "protan":
		return [3]RGB{{0.152286, 1.052583, -0.204868}, {0.114503, 0.786281, 0.099216}, {-0.003882, -0.048116, 1.051998}}
	case "deutan":
		return [3]RGB{{0.367322, 0.860646, -0.227968}, {0.280085, 0.672501, 0.047413}, {-0.011820, 0.042940, 0.968881}}
	case "tritan":
		return [3]RGB{{1.255528, -0.076749, -0.178779}, {-0.078411, 0.930809, 0.147602}, {0.004733, 0.691367, 0.3039}}
	}
	return [3]RGB{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
}

func CheckPalette(colors []string, mode Mode, kind Kind, surface string) (Report, error) {
	if mode != Light && mode != Dark {
		return Report{}, fmt.Errorf("mode must be light or dark")
	}
	if kind == "" {
		kind = Categorical
	}
	minimum := 2
	switch kind {
	case Text, Mark:
		minimum = 1
	case Diverging:
		minimum = 3
	case Categorical, Sequential, Status:
	default:
		return Report{}, fmt.Errorf("unknown palette kind")
	}
	if len(colors) < minimum || len(colors) > 32 {
		return Report{}, fmt.Errorf("expected %d to 32 colors for %s", minimum, kind)
	}
	if kind == Diverging && len(colors)%2 == 0 {
		return Report{}, fmt.Errorf("diverging requires an odd number of stops, with the neutral at the center")
	}
	if surface == "" {
		surface = "#ffffff"
		if mode == Dark {
			surface = "#111827"
		}
	}
	background, err := ParseHex(surface)
	if err != nil {
		return Report{}, err
	}
	background = Linearize(background)
	report := Report{
		Mode: mode, Kind: kind, Surface: surface,
		Policy:  Policy{Version: 1, Distance: 0.08, LightnessStep: 0.04, MarkContrast: 3, TextContrast: 4.5},
		Model:   "Machado, Oliveira & Fernandes 2009, severity 1.0; linear sRGB, channel clipping; Euclidean OKLab",
		Scope:   "Heuristic numeric palette screening only; not WCAG conformance or guaranteed perceptual distinguishability. Tritan simulation approximates tritanomaly, not tritanopia. Non-color encoding and rendered verification remain required.",
		Samples: []Sample{}, Pairs: []Pair{}, Failures: []string{},
	}
	linear := make([]RGB, len(colors))
	for i, color := range colors {
		rgb, err := ParseHex(color)
		if err != nil {
			return Report{}, err
		}
		linear[i] = Linearize(rgb)
		lab := OKLab(linear[i])
		ratio := Contrast(linear[i], background)
		required := report.Policy.MarkContrast
		if kind == Text {
			required = report.Policy.TextContrast
		}
		if ratio < required {
			report.Failures = append(report.Failures, fmt.Sprintf("color %d %s contrast %.3f < %g:1 against %s; change color/surface or use a separately checked boundary", i+1, color, ratio, required, surface))
		}
		report.Samples = append(report.Samples, Sample{Color: color, L: lab[0], C: math.Hypot(lab[1], lab[2]), H: math.Mod(math.Atan2(lab[2], lab[1])*180/math.Pi+360, 360), Contrast: ratio})
	}
	if kind != Text && kind != Mark {
		for _, vision := range []string{"normal", "protan", "deutan", "tritan"} {
			labs := make([]RGB, len(linear))
			for i, rgb := range linear {
				if vision != "normal" {
					rgb = Simulate(rgb, visionMatrix(vision))
				}
				labs[i] = OKLab(rgb)
			}
			for left := 0; left < len(labs); left++ {
				for right := left + 1; right < len(labs); right++ {
					if kind == Sequential && right != left+1 {
						continue
					}
					a, b := labs[left], labs[right]
					distance := math.Sqrt(math.Pow(a[0]-b[0], 2) + math.Pow(a[1]-b[1], 2) + math.Pow(a[2]-b[2], 2))
					report.Pairs = append(report.Pairs, Pair{Left: left + 1, Right: right + 1, Vision: vision, Distance: distance})
					if distance < report.Policy.Distance {
						report.Failures = append(report.Failures, fmt.Sprintf("%s pair %d/%d distance %.4f < %g; change colors or add non-color encoding (still FAIL)", vision, left+1, right+1, distance, report.Policy.Distance))
					}
				}
			}
			if kind == Sequential || kind == Diverging {
				arms := [][]RGB{labs}
				if kind == Diverging {
					mid := len(labs) / 2
					first := make([]RGB, mid+1)
					for i := range first {
						first[i] = labs[mid-i]
					}
					arms = [][]RGB{first, labs[mid:]}
				}
				directions := []float64{}
				for _, arm := range arms {
					direction := math.Copysign(1, arm[1][0]-arm[0][0])
					directions = append(directions, direction)
					for i := 1; i < len(arm); i++ {
						step := arm[i][0] - arm[i-1][0]
						if math.Abs(step) < report.Policy.LightnessStep || math.Copysign(1, step) != direction {
							report.Failures = append(report.Failures, fmt.Sprintf("%s %s lightness must be monotonic with steps >= %g", vision, kind, report.Policy.LightnessStep))
							break
						}
					}
				}
				if kind == Diverging && directions[0] != directions[1] {
					report.Failures = append(report.Failures, fmt.Sprintf("%s diverging arms must move in the same lightness direction away from neutral", vision))
				}
			}
		}
	}
	report.Pass = len(report.Failures) == 0
	return report, nil
}
