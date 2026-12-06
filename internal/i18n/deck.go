package i18n

import "strings"

type DeckLabelSet struct {
	Autoplay                string `json:"autoplay"`
	BackToTop               string `json:"backToTop"`
	CurrentPlaybackProgress string `json:"currentPlaybackProgress"`
	ExitFullscreen          string `json:"exitFullscreen"`
	Fullscreen              string `json:"fullscreen"`
	Last                    string `json:"last"`
	LastSection             string `json:"lastSection"`
	MobileSectionNavigation string `json:"mobileSectionNavigation"`
	Next                    string `json:"next"`
	Pause                   string `json:"pause"`
	PauseAutoplay           string `json:"pauseAutoplay"`
	SectionNavigation       string `json:"sectionNavigation"`
	Separator               string `json:"separator"`
	Top                     string `json:"top"`
}

func DeckLabels(lang string, nextUnit string) DeckLabelSet {
	if strings.HasPrefix(strings.ToLower(lang), "zh") {
		next := "下一节"
		if nextUnit == "page" {
			next = "下一页"
		}
		return DeckLabelSet{"自动播放", "回到顶部", "当前播放进度", "退出全屏", "全屏", "末页", "最后一页", "移动端章节导航", next, "暂停", "暂停自动播放", "章节导航", "：", "顶部"}
	}
	next := "Next section"
	if nextUnit == "page" {
		next = "Next page"
	}
	return DeckLabelSet{"Autoplay", "Back to top", "Current playback progress", "Exit fullscreen", "Fullscreen", "Last", "Last section", "Mobile section navigation", next, "Pause", "Pause autoplay", "Section navigation", ": ", "Top"}
}
