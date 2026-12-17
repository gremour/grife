package interpreter

// Russian noun/adjective declension for the `decline_ru` built-in.
//
// This is a pragmatic, ending-driven inflector, not a full morphological
// analyser. It takes the nominative form of a single word and produces one of
// the oblique case forms (rod/dat/vin/tv/pr). Part of speech is guessed from the
// ending (an adjective-looking suffix `-ый/-ий/-ой / -ая/-яя / -ое/-ее` declines
// as an adjective, anything else as a noun). Gender is taken from the caller
// when given; otherwise it is guessed from the ending. The author may always
// hand-write a `name_*` form to override any exception (see §7.6).

import "strings"

// declineRu renders `word` in `caseCode`. `caseCode` is one of
// rod/dat/vin/tv/pr; "im" (or "") returns the word unchanged (the nominative is
// the base form, never re-derived). `gender` is 'm'/'f'/'n', or 0 to guess.
// `anima` marks an animate object: for a masculine noun/adjective the
// accusative then takes the genitive form (волк→волка, серый→серого) instead of
// falling back to the nominative, which is reserved for the inanimate case.
func declineRu(word, caseCode string, gender byte, anima bool) string {
	if caseCode == "" || caseCode == "im" {
		return word
	}
	rs := []rune(word)
	if len(rs) == 0 {
		return word
	}
	// An adjective-shaped ending selects the adjective paradigm.
	if len(rs) >= 2 {
		t := string(rs[len(rs)-2:])
		switch t {
		case "ый", "ой":
			return declineAdj(rs, 'm', false, caseCode, anima)
		case "ий":
			// `-ий` is hard when the stem ends in г/к/х (маленький,
			// строгий), otherwise soft (синий, горячий).
			soft := true
			if len(rs) >= 3 && isVelarAfter(rs[len(rs)-3]) {
				soft = false
			}
			return declineAdj(rs, 'm', soft, caseCode, anima)
		case "ая":
			return declineAdj(rs, 'f', false, caseCode, false)
		case "яя":
			return declineAdj(rs, 'f', true, caseCode, false)
		case "ое":
			return declineAdj(rs, 'n', false, caseCode, false)
		case "ее":
			return declineAdj(rs, 'n', true, caseCode, false)
		}
	}
	if gender == 0 {
		gender = guessNounGender(rs)
	}
	switch gender {
	case 'f':
		return declineFem(rs, caseCode)
	case 'n':
		return declineNeut(rs, caseCode)
	default:
		return declineMasc(rs, caseCode, anima)
	}
}

func isVelarAfter(r rune) bool {
	switch r {
	case 'г', 'к', 'х':
		return true
	}
	return false
}

func isHush(r rune) bool {
	switch r {
	case 'г', 'к', 'х', 'ж', 'ш', 'ч', 'щ':
		return true
	}
	return false
}

// declineAdj declines an adjective given by its rune slice (nominative full
// form) in `gender`/`soft`. Removing the two-letter ending yields the stem.
// `anima` marks an animate masculine: the accusative then mirrors the genitive
// (дубóвый→дубово́го), which Russian requires for every word in an animate
// noun phrase, not just the noun.
func declineAdj(rs []rune, gender byte, soft bool, caseCode string, anima bool) string {
	stem := rs[:len(rs)-2]
	var e string
	switch gender {
	case 'f':
		switch caseCode {
		case "rod", "dat", "tv", "pr":
			if soft {
				e = "ей"
			} else {
				e = "ой"
			}
		case "vin":
			if soft {
				e = "юю"
			} else {
				e = "ую"
			}
		}
	case 'n':
		switch caseCode {
		case "rod":
			if soft {
				e = "его"
			} else {
				e = "ого"
			}
		case "dat":
			if soft {
				e = "ему"
			} else {
				e = "ому"
			}
		case "vin":
			return string(rs)
		case "tv":
			if soft {
				e = "им"
			} else {
				e = "ым"
			}
		case "pr":
			if soft {
				e = "ем"
			} else {
				e = "ом"
			}
		}
	default: // 'm'
		switch caseCode {
		case "rod":
			if soft {
				e = "его"
			} else {
				e = "ого"
			}
		case "dat":
			if soft {
				e = "ему"
			} else {
				e = "ому"
			}
		case "vin":
			// Inanimate masculine: accusative equals nominative.
			if anima {
				// Accusative of an animate masculine adjective = genitive.
				if soft {
					e = "его"
				} else {
					e = "ого"
				}
			} else {
				return string(rs)
			}
		case "tv":
			if soft {
				e = "им"
			} else {
				e = "ым"
			}
		case "pr":
			if soft {
				e = "ем"
			} else {
				e = "ом"
			}
		}
	}
	return string(stem) + e
}

// guessNounGender guesses a noun's gender from its final rune.
func guessNounGender(rs []rune) byte {
	switch rs[len(rs)-1] {
	case 'а', 'я':
		return 'f'
	case 'о', 'е':
		return 'n'
	case 'ь':
		// Ambiguous (дверь f, конь m); feminine is more common, and a
		// caller that cares passes .gender explicitly.
		return 'f'
	default:
		return 'm'
	}
}

// declineMasc declines a masculine noun. `anima` marks an animate noun: its
// accusative equals the genitive (волк→волка, конь→коня); an inanimate
// masculine keeps the nominative in the accusative (стол→стол).
func declineMasc(rs []rune, caseCode string, anima bool) string {
	last := rs[len(rs)-1]
	soft := last == 'й' || last == 'ь'
	stem := rs
	if soft {
		stem = rs[:len(rs)-1]
	}
	switch caseCode {
	case "rod":
		if soft {
			return string(stem) + "я"
		}
		return string(stem) + "а"
	case "dat":
		if soft {
			return string(stem) + "ю"
		}
		return string(stem) + "у"
	case "vin":
		if anima {
			// Animate masculine: accusative = genitive.
			if soft {
				return string(stem) + "я"
			}
			return string(stem) + "а"
		}
		// Inanimate masculine: accusative = nominative.
		return string(rs)
	case "tv":
		if soft {
			return string(stem) + "ем"
		}
		// горо́д→городом, ключ→ключом, стол→столом.
		return string(stem) + "ом"
	case "pr":
		return string(stem) + "е"
	}
	return string(rs)
}

// declineFem declines a feminine noun.
func declineFem(rs []rune, caseCode string) string {
	last := rs[len(rs)-1]
	word := string(rs)
	switch last {
	case 'а':
		stem := rs[:len(rs)-1]
		switch caseCode {
		case "rod":
			// After г/к/х/ж/ш/ч/щ → -и (рука→руки, туча→тучи), else -ы (карта→карты).
			if len(stem) > 0 && isHush(stem[len(stem)-1]) {
				return string(stem) + "и"
			}
			return string(stem) + "ы"
		case "dat":
			return string(stem) + "е"
		case "vin":
			return string(stem) + "у"
		case "tv":
			return string(stem) + "ой"
		case "pr":
			return string(stem) + "е"
		}
	case 'я':
		// `-ия` (армия, станция): dative/prepositional become -ии.
		if strings.HasSuffix(word, "ия") {
			stem := rs[:len(rs)-1]
			switch caseCode {
			case "rod", "dat", "pr":
				return string(stem) + "и"
			case "vin":
				return string(stem) + "ю"
			case "tv":
				return string(stem) + "ей"
			}
		}
		stem := rs[:len(rs)-1]
		switch caseCode {
		case "rod":
			return string(stem) + "и"
		case "dat":
			return string(stem) + "е"
		case "vin":
			return string(stem) + "ю"
		case "tv":
			return string(stem) + "ей"
		case "pr":
			return string(stem) + "е"
		}
	case 'ь':
		stem := rs[:len(rs)-1]
		switch caseCode {
		case "rod", "dat", "pr":
			return string(stem) + "и"
		case "vin":
			return word
		case "tv":
			return string(stem) + "ью"
		}
	}
	return word
}

// declineNeut declines a neuter noun.
func declineNeut(rs []rune, caseCode string) string {
	last := rs[len(rs)-1]
	stem := rs
	if last == 'о' || last == 'е' {
		stem = rs[:len(rs)-1]
	}
	switch caseCode {
	case "rod":
		if last == 'е' {
			return string(stem) + "я"
		}
		return string(stem) + "а"
	case "dat":
		if last == 'е' {
			return string(stem) + "ю"
		}
		return string(stem) + "у"
	case "vin":
		// Inanimate neuter: accusative = nominative.
		return string(rs)
	case "tv":
		if last == 'е' {
			return string(stem) + "ем"
		}
		return string(stem) + "ом"
	case "pr":
		return string(stem) + "е"
	}
	return string(rs)
}
