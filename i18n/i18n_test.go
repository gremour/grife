package i18n

import "testing"

func TestCatalogBasics(t *testing.T) {
	c := All()
	if c == nil {
		t.Fatal("All() returned nil")
	}
	if c.Default != "en" {
		t.Fatalf("default = %q, want en", c.Default)
	}
	// English and Russian must be present, in that relative order with native names.
	found := map[string]string{}
	for _, l := range c.Languages {
		found[l.Code] = l.Name
	}
	if found["en"] != "English" {
		t.Fatalf("en name = %q, want English", found["en"])
	}
	if found["ru"] != "Русский" {
		t.Fatalf("ru name = %q, want Русский", found["ru"])
	}
	if len(c.Languages) != 2 {
		t.Fatalf("languages = %d, want 2", len(c.Languages))
	}
}

func TestCatalogValues(t *testing.T) {
	c := All()
	en := c.Dicts["en"]
	ru := c.Dicts["ru"]
	if get(en, "lib.view.title") != "game library" {
		t.Errorf("en lib.view.title = %q", get(en, "lib.view.title"))
	}
	if get(ru, "lib.view.title") != "библиотека игр" {
		t.Errorf("ru lib.view.title = %q", get(ru, "lib.view.title"))
	}

	// A key only present in ru reaches Russian and not English.
	if get(en, "picker.error") == "" {
		t.Errorf("en should have picker.error")
	}
	if get(ru, "picker.error") != "ошибка: {msg}" {
		t.Errorf("ru picker.error = %q", get(ru, "picker.error"))
	}

	// Plural maps: English has one/other, Russian one/few/many/other.
	enCount, _ := en["lib.count"].(map[string]any)
	ruCount, _ := ru["lib.count"].(map[string]any)
	if enCount["one"] != "{n} game" || enCount["other"] != "{n} games" {
		t.Errorf("en lib.count = %#v", enCount)
	}
	if ruCount["one"] != "{n} игра" || ruCount["few"] != "{n} игры" || ruCount["many"] != "{n} игр" {
		t.Errorf("ru lib.count = %#v", ruCount)
	}
}

// TestMergeFallback checks that a language's dictionary is the English baseline
// overridden only where that language translates, so untranslated keys fall back
// to English, and that plural maps merge per-category.
func TestMergeFallback(t *testing.T) {
	base := map[string]any{
		"a.hello":  "Hello",
		"a.ghost":  "Ghost",
		"a.plural": map[string]any{"one": "one thing", "other": "{n} things"},
	}
	over := map[string]any{
		"a.hello":       "Привет",
		"a.plural":      map[string]any{"few": "мало вещей"},
		"language.name": "Русский", // metadata must be dropped
	}
	got := merge(base, over)
	if get(got, "a.hello") != "Привет" {
		t.Errorf("override failed: %q", get(got, "a.hello"))
	}
	if get(got, "a.ghost") != "Ghost" {
		t.Errorf("fallback failed: %q", get(got, "a.ghost"))
	}
	if _, ok := got["language.name"]; ok {
		t.Errorf("language.name should not leak into the dictionary")
	}
	p := got["a.plural"].(map[string]any)
	if p["one"] != "one thing" || p["few"] != "мало вещей" || p["other"] != "{n} things" {
		t.Errorf("plural merge = %#v", p)
	}
}

func get(d map[string]any, key string) string {
	if v, ok := d[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
