package palette

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

func compareJSON(t *testing.T, path string, actual, expected any) {
	t.Helper()
	switch want := expected.(type) {
	case float64:
		got, ok := actual.(float64)
		tolerance := 1e-12
		if strings.HasSuffix(path, ".h") {
			tolerance = 1e-6
		}
		if !ok || math.Abs(got-want) > tolerance {
			t.Errorf("%s: got %v, want %.15g", path, actual, want)
		}
	case map[string]any:
		got, ok := actual.(map[string]any)
		if !ok || len(got) != len(want) {
			t.Fatalf("%s: object shape mismatch", path)
		}
		for key, value := range want {
			compareJSON(t, path+"."+key, got[key], value)
		}
	case []any:
		got, ok := actual.([]any)
		if !ok || len(got) != len(want) {
			t.Fatalf("%s: array shape mismatch", path)
		}
		for i := range want {
			compareJSON(t, fmt.Sprintf("%s[%d]", path, i), got[i], want[i])
		}
	default:
		if !reflect.DeepEqual(actual, expected) {
			t.Errorf("%s: got %v, want %v", path, actual, expected)
		}
	}
}

func TestReportsMatchTypeScriptV030(t *testing.T) {
	data, err := os.ReadFile("testdata/v0.3-reports.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Input struct {
			Colors  []string
			Mode    Mode
			Kind    Kind
			Surface string
		}
		Report any
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for i, item := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			report, err := CheckPalette(item.Input.Colors, item.Input.Mode, item.Input.Kind, item.Input.Surface)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			var actual any
			if err := json.Unmarshal(encoded, &actual); err != nil {
				t.Fatal(err)
			}
			compareJSON(t, "report", actual, item.Report)
		})
	}
}

func TestScreeningDecisions(t *testing.T) {
	for _, item := range []struct {
		name    string
		colors  []string
		mode    Mode
		kind    Kind
		pass    bool
		failure string
	}{
		{"contrast-pass", []string{"#000"}, Light, Text, true, ""},
		{"contrast-fail", []string{"#888"}, Light, Text, false, "contrast"},
		{"dark-pass", []string{"#fff"}, Dark, Text, true, ""},
		{"cvd-fail", []string{"#ff0000", "#008000"}, Light, Categorical, false, "protan pair"},
		{"cvd-pass", []string{"#000", "#555"}, Light, Status, true, ""},
		{"sequential-pass", []string{"#000", "#333", "#777"}, Light, Sequential, true, ""},
		{"sequential-turn", []string{"#000", "#777", "#333"}, Light, Sequential, false, "monotonic"},
		{"sequential-small-step", []string{"#333", "#343434"}, Light, Sequential, false, "lightness"},
		{"diverging-arms", []string{"#000", "#777", "#fff"}, Light, Diverging, false, "same lightness direction"},
	} {
		t.Run(item.name, func(t *testing.T) {
			report, err := CheckPalette(item.colors, item.mode, item.kind, "")
			if err != nil || report.Pass != item.pass {
				t.Fatalf("pass=%v error=%v failures=%v", report.Pass, err, report.Failures)
			}
			if item.failure != "" && !strings.Contains(strings.Join(report.Failures, "\n"), item.failure) {
				t.Fatal("missing rejection reason")
			}
			if item.name == "cvd-fail" && (len(report.Failures) != 1 || report.Pairs[0].Distance < .08) {
				t.Fatal("fixture must pass normal vision and fail only CVD")
			}
		})
	}
}

func TestInvalidPaletteInputs(t *testing.T) {
	for _, value := range []string{"", "#12", "#abcd", "#12345678", "123456", "#ggg", " #fff", "#fff\n", "rgb(0 0 0)"} {
		if _, err := ParseHex(value); err == nil {
			t.Errorf("accepted invalid color %q", value)
		}
	}
	for _, item := range []struct {
		colors  []string
		mode    Mode
		kind    Kind
		surface string
	}{
		{[]string{"#000"}, "", Text, ""},
		{nil, Light, Text, ""},
		{[]string{"#000"}, Light, Categorical, ""},
		{[]string{"#000", "#333", "#666", "#999"}, Light, Diverging, ""},
		{[]string{"#000"}, Light, "other", ""},
		{[]string{"#000"}, Light, Mark, "transparent"},
		{[]string{"invalid"}, Light, Mark, ""},
		{make([]string, 33), Light, Text, ""},
	} {
		if _, err := CheckPalette(item.colors, item.mode, item.kind, item.surface); err == nil {
			t.Errorf("accepted invalid palette: %+v", item)
		}
	}
	rgb, err := ParseHex("#aBc")
	full, _ := ParseHex("#aabbcc")
	if err != nil || rgb != full {
		t.Fatal("short hex expansion mismatch")
	}
	if Contrast(Linearize(RGB{}), Linearize(RGB{1, 1, 1})) != 21 {
		t.Fatal("black/white contrast must be 21")
	}
}
