package executor

import (
	"strings"
	"unicode"
)

// sentenceEnd reports whether r is a sentence-terminating punctuation mark.
// Question/exclamation marks and an ellipsis (single rune … ) end a sentence as
// well as a period.
func sentenceEnd(r rune) bool {
	switch r {
	case '.', '!', '?', '…':
		return true
	}
	return false
}

// normalizeText applies light sentence normalization to the player-facing output
// text (the game's result text plus any print()/bare-string output), leaving
// debug() output and errors untouched:
//
//   - the first letter of each sentence is capitalized;
//   - the text gains a trailing period when it does not already end in
//     sentence-ending punctuation.
//
// Sentences are delimited by the punctuation . ! ? … . A terminator only closes
// a sentence when it is followed by whitespace (or is the final character), so
// it never splits an e-mail ("mail.ru"), a decimal ("3.5") or an abbreviation
// ("и т.д."). Leading and trailing whitespace is trimmed from the result.
func normalizeText(s string) string {
	s = strings.TrimFunc(s, unicode.IsSpace)
	if s == "" {
		return s
	}
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	newSentence := true // the very first letter heads the first sentence
	for i, r := range runes {
		if newSentence && !unicode.IsSpace(r) {
			// The first letter after whitespace heads a sentence: capitalize it.
			b.WriteRune(unicode.ToUpper(r))
			newSentence = false
			continue
		}
		b.WriteRune(r)
		if sentenceEnd(r) && (i == len(runes)-1 || unicode.IsSpace(runes[i+1])) {
			// A sentence just ended (only when a break actually follows), so the
			// next non-space letter starts a new sentence.
			newSentence = true
		}
	}
	if !sentenceEnd(runes[len(runes)-1]) {
		b.WriteString(".")
	}
	return b.String()
}

// normalizeResult builds a Result whose player-facing Text has been normalized.
// Debug and errors pass through unchanged — normalization applies only to the
// text the player sees on stdout.
func normalizeResult(text string, dbg []string) *Result {
	return &Result{Text: normalizeText(text), Debug: dbg}
}
