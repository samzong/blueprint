package i18n

import (
	"encoding/json"
	"testing"
)

func TestDeckLabels(t *testing.T) {
	for _, tc := range []struct{ lang, unit, next, fullscreen string }{{"en", "section", "Next section", "Fullscreen"}, {"fr", "page", "Next page", "Fullscreen"}, {"zh-CN", "page", "下一页", "全屏"}, {"ZH-tw", "section", "下一节", "全屏"}} {
		labels := DeckLabels(tc.lang, tc.unit)
		if labels.Next != tc.next || labels.Fullscreen != tc.fullscreen {
			t.Fatalf("labels: %+v", labels)
		}
		raw, _ := json.Marshal(labels)
		var values map[string]string
		json.Unmarshal(raw, &values)
		if len(values) != 14 {
			t.Fatalf("runtime labels: %s", raw)
		}
		for key, value := range values {
			if value == "" {
				t.Fatalf("empty %s", key)
			}
		}
	}
}
