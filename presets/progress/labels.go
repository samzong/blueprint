package progress

import "strings"

type Labels struct {
	Status         map[string]string
	ItemStatus     map[string]string
	Decisions      string
	Recommendation string
	Plan           string
	Current        string
	Next           string
	Completed      string
	Complete       string
	NoCurrent      string
	NoNext         string
	NoCompleted    string
	Resume         string
	CurrentPhase   string
	Updated        string
}

func labelsForLang(lang string) Labels {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "zh") {
		return zhCNLabels()
	}
	return Labels{
		Status: map[string]string{
			"on_track": "On track",
			"at_risk":  "At risk",
			"blocked":  "Blocked",
			"done":     "Done",
		},
		ItemStatus: map[string]string{
			"active":  "Active",
			"blocked": "Blocked",
			"next":    "Next",
			"done":    "Done",
			"dropped": "Dropped",
		},
		Decisions:      "Your decision",
		Recommendation: "Recommendation",
		Plan:           "Plan",
		Current:        "In progress",
		Next:           "Next",
		Completed:      "Completed",
		Complete:       "complete",
		NoCurrent:      "No active or blocked items.",
		NoNext:         "No next items.",
		NoCompleted:    "No completed items.",
		Resume:         "Resume session",
		CurrentPhase:   "Current",
		Updated:        "Updated",
	}
}
