package main

import "regexp"

// A game may place simple emphasis markup — <b>…</b> and <i>…</i> — in the text
// returned by its verbs (see `room.describe` in stdlib/stdru.grife, which wraps
// the room title and the exits list). congrife renders this markup with ANSI colors
// when the output is a real terminal, and silently strips the tags when it is
// piped, so redirected output stays clean plain text.
var (
	boldRe = regexp.MustCompile(`(?is)<b>(.*?)</b>`)
	italRe = regexp.MustCompile(`(?is)<i>(.*?)</i>`)
)

// renderText replaces the emphasis tags in s with ANSI colors when color is
// true (bold → bright yellow, italic → голубой), or removes the tags, keeping
// the inner text, when color is false. It is not a full HTML/grife parser: the
// tags are exactly the two literal pairs above, and nesting is not handled.
func renderText(s string, color bool) string {
	if color {
		s = boldRe.ReplaceAllString(s, ansiBold+"$1"+ansiReset)
		s = italRe.ReplaceAllString(s, ansiItalic+"$1"+ansiReset)
	} else {
		s = boldRe.ReplaceAllString(s, "$1")
		s = italRe.ReplaceAllString(s, "$1")
	}
	return s
}
