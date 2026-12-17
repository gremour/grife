package executor

import "testing"

func TestNormalizeText(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		// Empty input stays empty.
		{"", ""},
		{"   \n  ", ""},
		// The very first letter is capitalized.
		{"ты взял шкатулку", "Ты взял шкатулку."},
		// A sentence that already ends in punctuation keeps it.
		{"всё готово!", "Всё готово!"},
		{"Посмотри? Да.", "Посмотри? Да."},
		// An ellipsis terminates a sentence.
		{"он задумался… не надо", "Он задумался… Не надо."},
		// Each sentence opens with a capital letter.
		{"идем. идем", "Идем. Идем."},
		{"стоп! стоп.", "Стоп! Стоп."},
		{"куда? туда", "Куда? Туда."},
		// Leading/trailing whitespace is trimmed.
		{"  привет  ", "Привет."},
		// A decimal and an abbreviation are not mistaken for a sentence end.
		{"цена 3.5 рубля и т.д.", "Цена 3.5 рубля и т.д."},
		// Newlines separate visual lines but not necessarily sentences. A tag-wrapped
		// line whose start is not preceded by a sentence terminator keeps the author's
		// capitalization, exactly as the shipped stdlib already emits it.
		{"<b>Кухня</b>\nуютная кухня.\n<i>Выходы: восток</i>", "<b>Кухня</b>\nуютная кухня.\n<i>Выходы: восток</i>."},
		// Non-space after a terminator keeps the sentence open (period closing
		// requires a break), so "3.5" is preserved even embedded mid-text.
		{"значение 1.618 золото", "Значение 1.618 золото."},
	}
	for _, c := range cases {
		if got := normalizeText(c.in); got != c.want {
			t.Errorf("normalizeText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
