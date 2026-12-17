package executor

import "strings"

// wordSame reports whether two words match for command parsing, treating the
// Russian letters `ё`/`Ё` and `е`/`Е` as interchangeable. An author may use
// either letter in a name (`ёлка` vs `елка`), and a player may address the
// object in either spelling; the fold makes the lookup case-insensitive with
// respect to yo. The compare is otherwise exact (case, diacritics other than
// yo are preserved).
func wordSame(a, b string) bool {
	return foldYo(a) == foldYo(b)
}

// foldYo maps every `ё` to `е` and every `Ё` to `Е`, so that matching treats the
// two letters as the same. Other runes are untouched.
func foldYo(s string) string {
	if !strings.ContainsAny(s, "ёЁ") {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case 'ё':
			return 'е'
		case 'Ё':
			return 'Е'
		}
		return r
	}, s)
}
