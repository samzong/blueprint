package markdown

import "fmt"

func zhCNLabels(documentCount int) Labels {
	return Labels{
		Copied:       "已复制",
		CopyAgentURL: "复制 Agent 链接",
		CopyDoc:      "复制本文 Markdown",
		CopyFailed:   "复制失败",
		Count:        fmt.Sprintf("%d 篇文档", documentCount),
		Download:     "下载全部",
		Empty:        "没有匹配的文档",
		Search:       "搜索文档",
		Source:       "原文",
	}
}
