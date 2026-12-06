package progress

func zhCNLabels() Labels {
	return Labels{
		Status: map[string]string{
			"on_track": "按计划推进",
			"at_risk":  "存在风险",
			"blocked":  "受阻",
			"done":     "已完成",
		},
		ItemStatus: map[string]string{
			"active":  "进行中",
			"blocked": "受阻",
			"next":    "待开始",
			"done":    "已完成",
			"dropped": "已取消",
		},
		Decisions:      "需要你决定",
		Recommendation: "建议",
		Plan:           "整体规划",
		Current:        "进行中",
		Next:           "后续",
		Completed:      "已完成",
		Complete:       "完成",
		NoCurrent:      "目前没有进行中或受阻的任务。",
		NoNext:         "没有后续任务。",
		NoCompleted:    "还没有已完成的任务。",
		Resume:         "恢复会话",
		CurrentPhase:   "当前",
		Updated:        "更新于",
	}
}
