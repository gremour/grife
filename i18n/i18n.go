// Package i18n embeds the translation catalog for the graphical front-ends (the
// web player and the desktop Wails client). The messages live as JSON files in
// this same directory (en.json, ru.json, ...); the Go side just parses and
// ships them to the browser/WebView, which performs the actual translation
// client-side from a shared helper (internal/web/assets/i18n.js).
//
// Adding a language = adding one JSON file; no Go changes are required. The
// English file is the baseline: any other language only needs the keys it
// translates, and missing keys automatically fall back to English (so a
// partially translated language still renders, and newly added English strings
// are picked up everywhere). Message values may be a flat string or a plural
// map keyed by the CLDR plural categories ("one"/"few"/"many"/"other") for
// messages that depend on a count (the front-end picks the category via
// Intl.PluralRules).
package i18n

import (
	"embed"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

//go:embed *.json
var files embed.FS

// Lang identifies one available language.
type Lang struct {
	Code string `json:"code"` // BCP 47-ish code, e.g. "en" or "ru"
	Name string `json:"name"` // the language's native name, e.g. "English"
}

// Catalog is the whole set of dictionaries handed to a front-end at once, so it
// can switch language on the fly without another round-trip.
type Catalog struct {
	Default   string                    `json:"default"`   // code of the baseline/default language
	Languages []Lang                    `json:"languages"` // available languages, in file order (en first)
	Dicts     map[string]map[string]any `json:"dicts"`     // code -> key -> message (string or plural map)
}

var (
	once    sync.Once
	catalog *Catalog
)

// All returns the parsed catalog (parsed once and cached). Each dictionary is
// the English baseline overridden by that language's own file, so untranslated
// keys resolve to English.
func All() *Catalog {
	once.Do(parse)
	return catalog
}

func parse() {
	entries, err := files.ReadDir(".")
	if err != nil {
		panic("i18n: read embedded directory: " + err.Error())
	}

	raw := map[string]map[string]any{}
	var order []string
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		code := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		data, err := files.ReadFile(e.Name())
		if err != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(data, &m) != nil {
			continue // skip malformed files rather than killing the players
		}
		raw[code] = m
		order = append(order, code)
	}

	sort.Strings(order) // deterministic order; en still set as default below

	// English is the baseline and the preferred default; fall back to the first
	// file if the repo has no en.json.
	baseCode := "en"
	if _, ok := raw["en"]; !ok {
		baseCode = ""
		if len(order) > 0 {
			baseCode = order[0]
		}
	}
	base := raw[baseCode]
	if base == nil {
		base = map[string]any{}
	}

	langs := make([]Lang, 0, len(order))
	dicts := make(map[string]map[string]any, len(order))
	for _, code := range order {
		name, _ := raw[code]["language.name"].(string)
		if name == "" {
			name = code
		}
		langs = append(langs, Lang{Code: code, Name: name})
		dicts[code] = merge(base, raw[code])
	}

	catalog = &Catalog{Default: baseCode, Languages: langs, Dicts: dicts}
}

// merge returns base overridden by over, deep-merging nested maps (so a plural
// map can override just one category). The special "language.name" key is
// metadata and is not carried into the dictionary.
func merge(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(over))
	for k, v := range base {
		if k == "language.name" {
			continue
		}
		out[k] = v
	}
	for k, v := range over {
		if k == "language.name" {
			continue
		}
		bv, bok := out[k]
		if bok {
			bm, bIsMap := bv.(map[string]any)
			vm, vIsMap := v.(map[string]any)
			if bIsMap && vIsMap {
				merged := make(map[string]any, len(bm)+len(vm))
				for mk, mv := range bm {
					merged[mk] = mv
				}
				for mk, mv := range vm {
					merged[mk] = mv
				}
				out[k] = merged
				continue
			}
		}
		out[k] = v
	}
	return out
}
