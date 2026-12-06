package tui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

func Text(value string, multiline bool) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t')) {
			return -1
		}
		return r
	}, ansi.Strip(value))
}

func Line(value string) string { return Text(value, false) }
