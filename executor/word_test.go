package executor

import "testing"

func TestFoldYo(t *testing.T) {
	cases := []struct{ in, want string }{
		// Lowercase and uppercase ё map to their е counterparts.
		{"ёлка", "елка"},
		{"ЁЛКА", "ЕЛКА"},
		// Text without ё passes through unchanged (same slice).
		{"елка", "елка"},
		{"ёж и ёрш", "еж и ерш"},
		{"ехать", "ехать"},
	}
	for _, c := range cases {
		if got := foldYo(c.in); got != c.want {
			t.Errorf("foldYo(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestWordSameYo(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		// Both spellings match regardless of which letter each side uses.
		{"ёлка", "елка", true},
		{"елка", "ёлка", true},
		{"ёлка", "ёлка", true},
		{"ЁЛКА", "ЕЛКА", true},
		{"ёж", "еж", true},
		// Different words still differ.
		{"ёлка", "ель", false},
		{"ёлка", "елкаи", false},
		// A different case is not folded: only yо vs е are interchangeable.
		{"ЁЛКА", "елка", false},
		{"Елка", "елка", false},
	}
	for _, c := range cases {
		if got := wordSame(c.a, c.b); got != c.want {
			t.Errorf("wordSame(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
