package archive

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
)

func TestArchiveZhCNLabels(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "src/archive.json", `{"title":"中文知识库","lang":"zh-CN"}`)
	writeTestFile(t, root, "src/docs/README.md", "# 概览\n\n这是中文文档内容。\n")

	p := New()
	entry, err := p.Create(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
	})
	if err != nil {
		t.Fatalf("Create zh-CN archive failed: %v", err)
	}
	htmlBytes, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(htmlBytes)
	for _, want := range []string{"下载全部", "搜索文档", "复制本文 Markdown", "1 篇文档", "没有匹配的文档"} {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("missing zh-CN label %q in HTML", want)
		}
	}
	llmsTxt, err := os.ReadFile(filepath.Join(root, "llms.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(llmsTxt), "概览") {
		t.Fatalf("expected CJK title in llms.txt: %s", string(llmsTxt))
	}
}
