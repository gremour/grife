package main

import (
	"strings"
	"testing"
)

func TestRenderTextColored(t *testing.T) {
	in := "<b>Погреб кухни</b>\nЗдесь сыро.\n<i>Выходы: запад</i>"
	got := renderText(in, true)
	want := ansiBold + "Погреб кухни" + ansiReset + "\nЗдесь сыро.\n" + ansiItalic + "Выходы: запад" + ansiReset
	if got != want {
		t.Fatalf("colored render mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestRenderTextStripsWhenUncolored(t *testing.T) {
	in := "<b>Погреб кухни</b>\nЗдесь сыро.\n<i>Выходы: запад</i>"
	got := renderText(in, false)
	if strings.ContainsAny(got, "<>") {
		t.Fatalf("tags must be stripped when uncolored, got %q", got)
	}
	want := "Погреб кухни\nЗдесь сыро.\nВыходы: запад"
	if got != want {
		t.Fatalf("uncolored render mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestRenderTextNoTags(t *testing.T) {
	in := "просто текст\nвторая строка"
	if got := renderText(in, true); got != in {
		t.Fatalf("plain text must be left alone, got %q", got)
	}
	if got := renderText(in, false); got != in {
		t.Fatalf("plain text must be left alone when uncolored, got %q", got)
	}
}

func TestRenderTextColorOnlyPairs(t *testing.T) {
	// An unmatched open tag is left as-is (not half-wrapped).
	in := "<b>не закрыто"
	if got := renderText(in, true); got != in {
		t.Fatalf("unmatched tag must not be wrapped, got %q", got)
	}
}
