package progress

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
)

func TestProgressZhCNLabels(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "src/progress.json", `{
  "title": "发布验收",
  "lang": "zh-CN",
  "goal": "完成全量验证并记录已知限制。",
  "updated_at": "2026-12-06T10:00:00+08:00",
  "status": "on_track",
  "decisions": [
    {
      "question": "是否保留兼容层？",
      "context": "旧项目依赖传统变量。",
      "recommendation": "保留最小 token 映射",
      "links": []
    }
  ],
  "phases": [
    {
      "id": "verify",
      "title": "验收阶段",
      "items": [
        {
          "id": "e2e",
          "title": "浏览器回归",
          "status": "active",
          "result": "正在检查关键交互路径。",
          "links": [],
          "session": "lody://session/00000000-0000-0000-0000-000000000002"
        }
      ]
    }
  ]
}`)

	p := New()
	entry, err := p.Create(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
	})
	if err != nil {
		t.Fatalf("Create zh-CN progress failed: %v", err)
	}
	raw, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(raw)
	for _, want := range []string{"按计划推进", "需要你决定", "进行中", "恢复会话", "更新于", "整体规划"} {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("missing zh-CN label %q", want)
		}
	}
}
