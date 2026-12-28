package parser

import (
	"strings"
	"testing"

	"github.com/gremour/grife/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mustParse parses one file and returns the finalized state, failing the test
// on any error.
func mustParse(t *testing.T, content string) *model.State {
	t.Helper()
	p := New()
	require.NoError(t, p.AddFile("test.grife", []byte(content)))
	s, err := p.Finalize()
	require.NoError(t, err)
	return s
}

func TestBasicValues(t *testing.T) {
	s := mustParse(t, `
room:
.name: Hello world
.level: 3
.ratio: 3.5
.flag: true
`)
	room := s.Get("room")
	require.NotNil(t, room)

	name := room.Fields["name"]
	require.Equal(t, model.KindString, name.Kind)
	assert.Equal(t, "Hello world", name.Str)

	level := room.Fields["level"]
	require.Equal(t, model.KindInt, level.Kind)
	assert.Equal(t, int64(3), level.Int)

	ratio := room.Fields["ratio"]
	require.Equal(t, model.KindFloat, ratio.Kind)
	assert.Equal(t, 3.5, ratio.Float)

	flag := room.Fields["flag"]
	require.Equal(t, model.KindBool, flag.Kind)
	assert.True(t, flag.Bool)
}

// Unary minus is supported on the declarative data layer: a negative integer or
// float literal is stored as a number, not a string.
func TestNegativeNumberLiterals(t *testing.T) {
	s := mustParse(t, `
room:
.below: -5
.bal: -0.25
`)
	v := s.Get("room").Fields["below"]
	require.Equal(t, model.KindInt, v.Kind)
	assert.Equal(t, int64(-5), v.Int)

	bal := s.Get("room").Fields["bal"]
	require.Equal(t, model.KindFloat, bal.Kind)
	assert.InDelta(t, -0.25, bal.Float, 1e-9)
}

func TestArrayValues(t *testing.T) {
	s := mustParse(t, `
room:
kitchen: room
.tags: ["quiet", "dark"]
.prices: [2, 4, 6, 8]
.ratio: [1.5, 2.5]
.neg: [-5, -10]
.flags: [true, false]
.holds: [@room]
.empty: []
.mixed: [1, 2, none, 4]
`)

	tags := s.Get("kitchen").Fields["tags"]
	require.Equal(t, model.KindArray, tags.Kind)
	assert.Equal(t, model.KindString, tags.ElemKind)
	require.Len(t, tags.Array, 2)
	assert.Equal(t, "quiet", tags.Array[0].Str)
	assert.Equal(t, "dark", tags.Array[1].Str)

	prices := s.Get("kitchen").Fields["prices"]
	require.Equal(t, model.KindArray, prices.Kind)
	assert.Equal(t, model.KindInt, prices.ElemKind)
	require.Len(t, prices.Array, 4)
	assert.Equal(t, int64(2), prices.Array[0].Int)
	assert.Equal(t, int64(8), prices.Array[3].Int)

	ratio := s.Get("kitchen").Fields["ratio"]
	assert.Equal(t, model.KindFloat, ratio.ElemKind)
	assert.InDelta(t, 2.5, ratio.Array[1].Float, 1e-9)

	neg := s.Get("kitchen").Fields["neg"]
	require.Equal(t, model.KindArray, neg.Kind)
	assert.Equal(t, model.KindInt, neg.ElemKind)
	assert.Equal(t, int64(-5), neg.Array[0].Int)
	assert.Equal(t, int64(-10), neg.Array[1].Int)

	flags := s.Get("kitchen").Fields["flags"]
	assert.Equal(t, model.KindBool, flags.ElemKind)
	assert.False(t, flags.Array[1].Bool)

	holds := s.Get("kitchen").Fields["holds"]
	require.Equal(t, model.KindArray, holds.Kind)
	assert.Equal(t, model.KindRef, holds.ElemKind)
	assert.Equal(t, "room", holds.Array[0].Ref)

	empty := s.Get("kitchen").Fields["empty"]
	require.Equal(t, model.KindArray, empty.Kind)
	assert.Equal(t, model.KindNone, empty.ElemKind)
	assert.Len(t, empty.Array, 0)

	// `none` is type-compatible and does not change the element type.
	mixed := s.Get("kitchen").Fields["mixed"]
	require.Len(t, mixed.Array, 4)
	assert.Equal(t, model.KindInt, mixed.ElemKind)
	assert.Equal(t, model.KindNone, mixed.Array[2].Kind)
}

// Unbracketed arrays: comma-separated values without surrounding brackets are
// read as arrays when they are unambiguously a list — each element a single
// word, all of the same type. Otherwise the value stays a plain string.
func TestUnbracketedArrays(t *testing.T) {
	s := mustParse(t, `
room:
kitchen: room
.names: в, на
.tags: quiet, dark
.levels: 1, 2, 3
.refs: @room, none
.mixed: red, blue, none
.title: Ready, steady, go
.call: foo(a, b)
.quoted: "Ready, steady, go"
`)
	kitchen := s.Get("kitchen")

	// A comma-separated list of single-word strings becomes a string array.
	names := kitchen.Fields["names"]
	require.Equal(t, model.KindArray, names.Kind)
	assert.Equal(t, model.KindString, names.ElemKind)
	require.Len(t, names.Array, 2)
	assert.Equal(t, "в", names.Array[0].Str)
	assert.Equal(t, "на", names.Array[1].Str)

	tags := kitchen.Fields["tags"]
	require.Equal(t, model.KindArray, tags.Kind)
	require.Len(t, tags.Array, 2)
	assert.Equal(t, "quiet", tags.Array[0].Str)
	assert.Equal(t, "dark", tags.Array[1].Str)

	levels := kitchen.Fields["levels"]
	require.Equal(t, model.KindArray, levels.Kind)
	assert.Equal(t, model.KindInt, levels.ElemKind)
	assert.Equal(t, int64(3), levels.Array[2].Int)

	rawRefs := kitchen.Fields["refs"]
	require.Equal(t, model.KindArray, rawRefs.Kind)
	assert.Equal(t, model.KindRef, rawRefs.ElemKind)
	assert.Equal(t, "room", rawRefs.Array[0].Ref)
	assert.Equal(t, model.KindNone, rawRefs.Array[1].Kind)

	mixed := kitchen.Fields["mixed"]
	require.Equal(t, model.KindArray, mixed.Kind)
	assert.Equal(t, model.KindString, mixed.ElemKind)
	assert.Equal(t, model.KindNone, mixed.Array[2].Kind)

	// A single-word, same-type comma list becomes an array — including a phrase
	// like "Ready, steady, go" (the author quotes it to force a string, §).
	title := kitchen.Fields["title"]
	require.Equal(t, model.KindArray, title.Kind)
	assert.Equal(t, model.KindString, title.ElemKind)
	assert.Equal(t, "Ready", title.Array[0].Str)

	// A multi-word element (internal space) means the whole value stays a string.
	call := kitchen.Fields["call"]
	require.Equal(t, model.KindString, call.Kind)
	assert.Equal(t, "foo(a, b)", call.Str)

	// Quoted: an explicit string with commas is preserved verbatim.
	quoted := kitchen.Fields["quoted"]
	require.Equal(t, model.KindString, quoted.Kind)
	assert.Equal(t, "Ready, steady, go", quoted.Str)
}

// Unbracketed arrays respect the same homogeneity rule as bracketed ones: a
// heterogeneous bare list is not a (valid) array — it falls back to a string.
func TestUnbracketedArrayHeterogeneous(t *testing.T) {
	s := mustParse(t, `
room:
.value: abc, 5
`)
	v := s.Get("room").Fields["value"]
	require.Equal(t, model.KindString, v.Kind)
	assert.Equal(t, "abc, 5", v.Str)
}

// A `.name_format` (or any list field) may reference its own object with a bare
// `.`; the `.` resolves to the declaring object (the head noun), exactly as if
// its id were written.
func TestDotSelfRefInListField(t *testing.T) {
	s := mustParse(t, `
room:
gray:
.name: серый
wolf:
.name: волк
.name_format: @gray, .
silver:
.name: серебрянный
key: silver
.name_format: [@silver, .]
`)
	nf := s.Get("wolf").Fields["name_format"]
	require.Equal(t, model.KindArray, nf.Kind)
	require.Len(t, nf.Array, 2)
	assert.Equal(t, model.KindRef, nf.Array[0].Kind)
	assert.Equal(t, "gray", nf.Array[0].Ref)
	// `.` became a reference to wolf itself.
	assert.Equal(t, model.KindRef, nf.Array[1].Kind)
	assert.Equal(t, "wolf", nf.Array[1].Ref)

	// The bracketed form works the same way.
	keyNF := s.Get("key").Fields["name_format"]
	require.Equal(t, model.KindArray, keyNF.Kind)
	assert.Equal(t, "key", keyNF.Array[1].Ref)
}

// A reference inside an array to an object declared later resolves in Finalize.
func TestArrayForwardRef(t *testing.T) {
	s := mustParse(t, `
shelf:
.holds: [@book]
book:
`)
	holds := s.Get("shelf").Fields["holds"]
	require.Equal(t, model.KindArray, holds.Kind)
	assert.Equal(t, "book", holds.Array[0].Ref)
}

// Reference lists may be written without commas, separated only by whitespace,
// both unbracketed (`.name_format: @gray .`) and bracketed (`[@gray .]`). A lone
// `.` in such a list is still the self-reference to the declaring object.
func TestCommaLessReferenceList(t *testing.T) {
	s := mustParse(t, `
room:
gray:
.name: серый
wild:
beast:
wolf:
.name: волк
.name_format: @gray .
.syn: @wild @beast
.bracketed: [@gray .]
`)
	wolf := s.Get("wolf")

	for _, field := range []string{"name_format", "bracketed"} {
		nf := wolf.Fields[field]
		require.Equal(t, model.KindArray, nf.Kind, field)
		require.Len(t, nf.Array, 2, field)
		assert.Equal(t, model.KindRef, nf.Array[0].Kind, field)
		assert.Equal(t, "gray", nf.Array[0].Ref, field)
		// `.` resolved to the declaring object (wolf).
		assert.Equal(t, model.KindRef, nf.Array[1].Kind, field)
		assert.Equal(t, "wolf", nf.Array[1].Ref, field)
	}

	syn := wolf.Fields["syn"]
	require.Equal(t, model.KindArray, syn.Kind)
	require.Len(t, syn.Array, 2)
	assert.Equal(t, "wild", syn.Array[0].Ref)
	assert.Equal(t, "beast", syn.Array[1].Ref)
}

// Comma-less reference splitting only applies to reference tokens: a value whose
// whitespace-separated words are not all references stays a plain string, and a
// single reference stays a single reference, never a one-element array.
func TestCommaLessReferenceListRestraint(t *testing.T) {
	s := mustParse(t, `
room:
.title: Hello world
wolf:
.name: волк
.single: @wild
wild:
`)
	// "Hello world": no reference tokens, stays a string.
	require.Equal(t, model.KindString, s.Get("room").Fields["title"].Kind)
	// A lone reference stays a bare reference, not an array.
	single := s.Get("wolf").Fields["single"]
	require.Equal(t, model.KindRef, single.Kind)
	assert.Equal(t, "wild", single.Ref)
}

// An inheritance list may omit commas: `thing: predescribed named` is the
// same as `thing: predescribed, named`. `@`-prefixed names are accepted and
// ignored.
func TestCommaLessParents(t *testing.T) {
	s := mustParse(t, `
named:
predescribed:
thing: predescribed named
alias: @named
`)
	thing := s.Get("thing")
	require.NotNil(t, thing)
	require.Equal(t, []string{"predescribed", "named"}, thing.Parents)
	require.NotNil(t, s.Get("alias"))
	assert.Equal(t, []string{"named"}, s.Get("alias").Parents)
}

func TestArrayHomogeneityError(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("kitchen:\n.tags: [\"a\", 5]\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "array element type mismatch")
	assert.Contains(t, err.Error(), "expected string, got int")
	assert.Contains(t, err.Error(), "--> a.grife:2:")
}

func TestArrayEmptyElementError(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("kitchen:\n.items: [1,,2]\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty element in array literal")
}

func TestArrayUnterminatedError(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("kitchen:\n.items: [1, 2\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unterminated array literal")
}

func TestArrayUnhomogeneousNonePermitted(t *testing.T) {
	// `none` in a typed array is allowed and preserves the element type.
	s := mustParse(t, `
kitchen:
.items: ["a", none, "b"]
`)
	v := s.Get("kitchen").Fields["items"]
	assert.Equal(t, model.KindString, v.ElemKind)
	assert.Equal(t, model.KindNone, v.Array[1].Kind)
}

// Object referenced before declaration (Go-style forward reference).
func TestForwardReference(t *testing.T) {
	s := mustParse(t, `
kitchen: room
room:
.name: Default room
`)
	kitchen := s.Get("kitchen")
	require.NotNil(t, kitchen)
	assert.Equal(t, []string{"room"}, kitchen.Parents)
	require.NotNil(t, s.Get("room"))

	// Lookup walks the parent chain.
	name, ok := s.Lookup(kitchen, "name")
	require.True(t, ok)
	assert.Equal(t, "Default room", name.Str)
}

func TestParentWithAt(t *testing.T) {
	s := mustParse(t, `
attic: @room
room:
.name: x
`)
	attic := s.Get("attic")
	require.NotNil(t, attic)
	assert.Equal(t, []string{"room"}, attic.Parents)
}

// A leading '*' is no longer the singleton-base syntax: it is rejected as an
// invalid object name (both on declaration ids and in parent lists).
func TestStarPrefixObjectNameRejected(t *testing.T) {
	for _, src := range []string{"*game:\n", "*:\n", "**game:\n"} {
		p := New()
		err := p.AddFile("t", []byte(src+"room:\n"))
		require.Error(t, err, "src %q should fail", src)
	}
}

func TestRefField(t *testing.T) {
	s := mustParse(t, `
kitchen:
.n: @cellar
cellar:
`)
	v, ok := s.Lookup(s.Get("kitchen"), "n")
	require.True(t, ok)
	require.Equal(t, model.KindRef, v.Kind)
	assert.Equal(t, "cellar", v.Ref)
	require.NotNil(t, s.Get("cellar"))
}

// A reference to an object declared later (or earlier) is fine — the check runs
// after all files are parsed.
func TestDanglingRef(t *testing.T) {
	p := New()
	require.NoError(t, p.AddFile("a.grife", []byte("kitchen:\n.n: @cellar\n")))
	_, err := p.Finalize()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cellar")
}

func TestTemplateField(t *testing.T) {
	s := mustParse(t, `
kitchen:
.desc: A cosy room. There are {.knives + .forks} utensils here.
.knives: 3
.forks: 10
`)
	v, ok := s.Lookup(s.Get("kitchen"), "desc")
	require.True(t, ok)
	require.Equal(t, model.KindTemplate, v.Kind)
	assert.Equal(t, "A cosy room. There are {.knives + .forks} utensils here.", v.TemplateString())
	require.Len(t, v.Parts, 3)
	require.NotNil(t, v.Parts[1].Block)
	assert.Equal(t, ".knives + .forks", v.Parts[1].Block.Text)
	// The block's `{` sits on line 3. Its column is `valuePos.Col` (col of the
	// value's first byte = 8, including the leading space after `:`) plus the
	// byte offset of `{` within the raw value (`"A cosy room. There are "` is
	// 23 bytes), so 8 + 23 = 31.
	assert.Equal(t, 3, v.Parts[1].Block.Line)
	assert.Equal(t, 31, v.Parts[1].Block.Col)
}

func TestDuplicateObject(t *testing.T) {
	p := New()
	require.NoError(t, p.AddFile("a.grife", []byte("room:\n")))
	err := p.AddFile("b.grife", []byte("room:\n"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate")
}

// TestConstants verifies top-level `NAME = value` constants of every simple
// type are stored in their own namespace and rendered in the state dump.
func TestConstants(t *testing.T) {
	s := mustParse(t, `
IM = im
LEVEL = 3
RATIO = 3.5
FLAG = true
NOTHING = none
`)
	consts := s.Constants()
	require.Len(t, consts, 5)
	assert.Equal(t, model.KindString, consts["IM"].Kind)
	assert.Equal(t, "im", consts["IM"].Str)
	assert.Equal(t, model.KindInt, consts["LEVEL"].Kind)
	assert.Equal(t, int64(3), consts["LEVEL"].Int)
	assert.Equal(t, model.KindFloat, consts["RATIO"].Kind)
	assert.Equal(t, 3.5, consts["RATIO"].Float)
	assert.Equal(t, model.KindBool, consts["FLAG"].Kind)
	assert.True(t, consts["FLAG"].Bool)
	assert.Equal(t, model.KindNone, consts["NOTHING"].Kind)

	dump := s.String()
	assert.Contains(t, dump, "const IM = \"im\"")
	assert.Contains(t, dump, "const LEVEL = 3")
}

// TestConstantLinkWithObjectDeclarations checks a constant avoids being confused
// with an object declaration: the constant and a following object coexist.
func TestConstantLinkWithObjectDeclarations(t *testing.T) {
	s := mustParse(t, "VIN = vin\nroom:\n.name: комната\n")
	assert.Equal(t, "vin", s.Constants()["VIN"].Str)
	assert.NotNil(t, s.Get("room"))
}

// TestConstantRejectsNonSimpleValues ensures a constant may only hold a simple
// literal: references, arrays, dictionaries and functions are rejected.
func TestConstantRejectsNonSimpleValues(t *testing.T) {
	cases := []struct{ decl, want string }{
		{"X = @foo", "simple literal"},
		{"X = [1, 2]", "simple literal"},
		{"X = a, b", "simple literal"},
		{"X = { .a = 1 }", "simple literal"},
		{"X = a, b => a", "simple literal"},
	}
	for _, tc := range cases {
		p := New()
		// A constant with a non-simple value fails during AddFile (constants are
		// parsed as declarations), before finalization.
		afErr := p.AddFile("test.grife", []byte(tc.decl+"\n"))
		finalErr := error(nil)
		if afErr == nil {
			_, finalErr = p.Finalize()
		}
		err := afErr
		if err == nil {
			err = finalErr
		}
		assert.Error(t, err, tc.decl)
		assert.Contains(t, err.Error(), tc.want, tc.decl)
	}
}

// TestDuplicateConstant ensures re-declaring a constant is a parse error.
func TestDuplicateConstant(t *testing.T) {
	p := New()
	err := p.AddFile("test.grife", []byte("X = 1\nX = 2\n"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate constant")
}

// TestFunctionPositionColumns ensures an explicit `=>` function value records
// the exact line and column of its `=>` on the declaration line.
func TestFunctionPositionColumns(t *testing.T) {
	s := mustParse(t, "\nkitchen:\nsum: a, b => a + b\n")
	v, ok := s.Functions()["sum"]
	require.True(t, ok)
	require.Equal(t, model.KindFunction, v.Kind)
	assert.Equal(t, 3, v.Fn.Line)
	// Line is `sum: a, b => a + b`: `parseValue` is given `valuePos` at the
	// first byte of `parentPart` (col 5) plus no leading whitespace, so Col=5.
	assert.Equal(t, 5, v.Fn.Col)
}

// TestReadBlockQuoteInsideSnippet ensures a `}` inside a double-quoted string
// within a snippet does not close the outer block.
func TestReadBlockQuoteInsideSnippet(t *testing.T) {
	s := mustParse(t, "kitchen:\n.desc: a { s = \"x}y\" } b\n")
	v, ok := s.Lookup(s.Get("kitchen"), "desc")
	require.True(t, ok)
	require.Equal(t, model.KindTemplate, v.Kind)
	require.Len(t, v.Parts, 3)
	require.NotNil(t, v.Parts[1].Block)
	assert.Equal(t, `s = "x}y"`, v.Parts[1].Block.Text)
}

// TestReadBlockEscapedBraces ensures `\{` / `\}` in an unquoted template are
// literal braces and do not open/close a snippet.
func TestReadBlockEscapedBraces(t *testing.T) {
	s := mustParse(t, "kitchen:\n.desc: Hello \\{ not \\} end\n")
	v, ok := s.Lookup(s.Get("kitchen"), "desc")
	require.True(t, ok)
	require.Equal(t, model.KindTemplate, v.Kind)
	// No block: both braces are escaped, so a single literal part remains.
	require.Len(t, v.Parts, 1)
	assert.Nil(t, v.Parts[0].Block)
	assert.Equal(t, "Hello { not } end", v.Parts[0].Text)
}

// TestReadBlockTooDeepNesting ensures the snippet nesting depth guard fires.
func TestReadBlockTooDeepNesting(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("kitchen:\n.desc: b {")
	for i := 0; i < maxBlockNesting+8; i++ {
		sb.WriteString(" {")
	}
	for i := 0; i < maxBlockNesting+8; i++ {
		sb.WriteString(" }")
	}
	sb.WriteString(" }\n")
	p := New()
	err := p.AddFile("t.grife", []byte(sb.String()))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "nesting too deep")
}

// TestEOLEscapingUnchanged ensures the explicit `\n` escape survives as a hard
// break while physical EOLs are folded (the escape is processed after folding).
func TestEOLEscapingUnchanged(t *testing.T) {
	s := mustParse(t, "kitchen:\n.desc: \"a\\nb\"\n")
	v, ok := s.Lookup(s.Get("kitchen"), "desc")
	require.True(t, ok)
	require.Equal(t, model.KindString, v.Kind)
	assert.Equal(t, "a\nb", v.Str)
}

// TestEOLFoldingDataLayer verifies the multistring folding at the data layer:
// with the `m"..."` prefix a single EOL -> space (surrounding whitespace
// trimmed) and a blank line -> one EOL. A plain `"..."` (raw) keeps everything.
func TestEOLFoldingDataLayer(t *testing.T) {
	s := mustParse(t, "kitchen:\n.para: m\"Line one.\n                Line two of the same paragraph.\n\n                A new paragraph.\"\n")
	v, ok := s.Lookup(s.Get("kitchen"), "para")
	require.True(t, ok)
	require.Equal(t, model.KindString, v.Kind)
	assert.Equal(t, "Line one. Line two of the same paragraph.\nA new paragraph.", v.Str)
}

// TestRawMultilineDataLayer verifies that a plain (raw) multi-line string keeps
// physical line breaks and indentation verbatim, without folding.
func TestRawMultilineDataLayer(t *testing.T) {
	s := mustParse(t, "kitchen:\n.para: \"Line one.\n                Line two.\n\n                Line three.\"\n")
	v, ok := s.Lookup(s.Get("kitchen"), "para")
	require.True(t, ok)
	require.Equal(t, model.KindString, v.Kind)
	assert.Equal(t, "Line one.\n                Line two.\n\n                Line three.", v.Str)
}

// TestRawMultilineDataLayerInnerQuotes ensures a raw string may contain double
// quotes (they are content, not delimiters) and still parses to its full text.
func TestRawMultilineDataLayerInnerQuotes(t *testing.T) {
	s := mustParse(t, "kitchen:\n.desc: \"скажи \\\"привет\\\", или просто \\\"hi\\\"\"\n")
	v, ok := s.Lookup(s.Get("kitchen"), "desc")
	require.True(t, ok)
	require.Equal(t, model.KindString, v.Kind)
	assert.Equal(t, "скажи \"привет\", или просто \"hi\"", v.Str)
}

// TestSingleQuoteDataLayer verifies that `'...'` delimits a quoted string in
// the data layer exactly like `"..."`: the outer `'` are dropped, escapes use
// the `'` form, and an apostrophe inside a double-quoted string stays content.
func TestSingleQuoteDataLayer(t *testing.T) {
	s := mustParse(t, "kitchen:\n.desc: 'Годы работы огрубили кожу'\n.quote: \"скажи \\\"hi\\\", а внутри 'апостроф'\"\n")
	v, ok := s.Lookup(s.Get("kitchen"), "desc")
	require.True(t, ok)
	require.Equal(t, model.KindString, v.Kind)
	assert.Equal(t, "Годы работы огрубили кожу", v.Str)

	q, ok := s.Lookup(s.Get("kitchen"), "quote")
	require.True(t, ok)
	require.Equal(t, model.KindString, q.Kind)
	assert.Equal(t, "скажи \"hi\", а внутри 'апостроф'", q.Str)
}

// TestSingleQuoteMultilineDataLayer verifies the `m` prefix works with the
// single-quote delimiter at the data layer.
func TestSingleQuoteMultilineDataLayer(t *testing.T) {
	s := mustParse(t, "kitchen:\n.para: m'Line one.\n                Line two.'\n")
	v, ok := s.Lookup(s.Get("kitchen"), "para")
	require.True(t, ok)
	require.Equal(t, model.KindString, v.Kind)
	assert.Equal(t, "Line one. Line two.", v.Str)
}

// TestSingleQuoteInterpolatesDataLayer verifies that a quoted string (single or
// double) at the data layer interpolates an unescaped `{ ... }` snippet exactly
// like an unquoted template: literal portions are unescaped, blocks are turned
// into lazy snippet parts, and an escaped `\{` stays a literal brace.
func TestSingleQuoteInterpolatesDataLayer(t *testing.T) {
	s := mustParse(t, "kitchen:\n.desc: 'От пальца остался {.n} обрубок'\n.ann: \"Use \\{ these \\} literally.\"\nb: x\nx:\n.n: 7\n")
	v, ok := s.Lookup(s.Get("kitchen"), "desc")
	require.True(t, ok)
	require.Equal(t, model.KindTemplate, v.Kind)
	require.Len(t, v.Parts, 3)
	assert.Equal(t, "От пальца остался ", v.Parts[0].Text)
	require.NotNil(t, v.Parts[1].Block)
	assert.Contains(t, v.Parts[1].Block.Text, ".n")
	assert.Equal(t, " обрубок", v.Parts[2].Text)

	ann, ok := s.Lookup(s.Get("kitchen"), "ann")
	require.True(t, ok)
	require.Equal(t, model.KindString, ann.Kind)
	assert.Equal(t, "Use { these } literally.", ann.Str)
}

func TestUnknownParent(t *testing.T) {
	p := New()
	require.NoError(t, p.AddFile("a.grife", []byte("kitchen: room\n")))
	_, err := p.Finalize()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unknown parent")
}

func TestInheritanceCycle(t *testing.T) {
	p := New()
	require.NoError(t, p.AddFile("a.grife", []byte("a: b\nb: a\n")))
	_, err := p.Finalize()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cycle")
}

func TestDiamond(t *testing.T) {
	// glass and fragile both inherit thing -> vase is a diamond. Diamonds are
	// allowed; a field is resolved left-to-right across the parent list.
	p := New()
	require.NoError(t, p.AddFile("a.grife", []byte(
		"thing:\n.foo: from-thing\n"+
			"glass: thing\n.foo: from-glass\n"+
			"fragile: thing\n.foo: from-fragile\n"+
			"vase: glass, fragile\n")))
	st, err := p.Finalize()
	require.NoError(t, err)
	// Leftmost parent subtree wins: glass (and its ancestor thing) beat fragile.
	v, ok := st.Lookup(st.Get("vase"), "foo")
	require.True(t, ok)
	require.Equal(t, "from-glass", v.Str)
}

func TestFieldOutsideObject(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte(".name: x\n"))
	assert.Error(t, err)
}

// TestDetachedQualifiedFieldForbidden locks in the ban on detached qualified
// fields: `obj.field: value` outside an object's declaration block is rejected,
// and must instead be written with a leading dot or as a `!` override.
func TestDetachedQualifiedFieldForbidden(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("room:\nkitchen: room\nkitchen.count: 13\n"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "must be declared with a leading dot beneath its object, or overridden with `!`")
}

// TestOverrideReplaceRewrites: `!!obj:` resets an existing object's parents and
// fields and rebuilds its body from the following `.field:` lines.
func TestOverrideReplaceRewrites(t *testing.T) {
	st := mustParse(t, `
room:
.name: Old
.level: 1
!!room:
.name: New
.visited: true
`)
	room := st.Get("room")
	require.NotNil(t, room)
	require.Empty(t, room.Parents)
	require.Len(t, room.Fields, 2)
	require.Equal(t, "New", room.Fields["name"].Str)
	v, ok := room.Fields["visited"]
	require.True(t, ok)
	require.True(t, v.Bool)
	// Replacing an object clears any captured shadows.
	require.Empty(t, room.Shadow)
}

// TestOverrideReplaceParents supplies a new parent list on `!!obj:`.
func TestOverrideReplaceParents(t *testing.T) {
	st := mustParse(t, `
base:
.foo: from-base
room: base
.name: Old
!!room: base
.name: New
`)
	room := st.Get("room")
	require.NotNil(t, room)
	require.Equal(t, []string{"base"}, room.Parents)
	require.Equal(t, "New", room.Fields["name"].Str)
	// The (re)set parent is honoured: .foo is read from base.
	foo, ok := st.Lookup(room, "foo")
	require.True(t, ok)
	require.Equal(t, "from-base", foo.Str)
}

// TestOverrideMergeKeepsParentsAndFields: `!obj:` merges into an existing
// object — its parents and any untouched fields are preserved, and a field the
// block re-declares captures its previous value as a shadow for super().
func TestOverrideMergeKeepsParentsAndFields(t *testing.T) {
	st := mustParse(t, `
base:
.shared: base-shared
room: base
.name: Old
.level: 1
!room:
.name: New
.visited: true
`)
	room := st.Get("room")
	require.NotNil(t, room)
	require.Equal(t, []string{"base"}, room.Parents)
	// Untouched directly-declared and inherited fields are preserved.
	require.Equal(t, int64(1), room.Fields["level"].Int)
	require.Equal(t, "New", room.Fields["name"].Str)
	require.True(t, room.Fields["visited"].Bool)
	shared, ok := st.Lookup(room, "shared")
	require.True(t, ok)
	require.Equal(t, "base-shared", shared.Str)
	// The re-declared field captured its previous value as a shadow.
	require.NotNil(t, room.Shadow)
	require.Equal(t, "Old", room.Shadow["name"].Str)
	// Fields not touched by the merge captured no shadow.
	_, shadowed := room.Shadow["visited"]
	assert.False(t, shadowed)
}

// TestOverrideMergeRejectsParents: `!obj:` keeps the object's parents, so a
// parent list is rejected (parents change only via `!!obj:`).
func TestOverrideMergeRejectsParents(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("room:\n!room: base\n"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "use '!!room:'")
}

// TestOverrideUndeclaredObjectError: `!` on an object that has never been
// declared is an error.
func TestOverrideUndeclaredObjectError(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("!ghost:\n.name: x\n"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cannot override undeclared object \"ghost\"")
}

// TestOverrideObjectTwiceError: a target may be overridden at most once, because
// the order in which files are parsed is not otherwise declared.
func TestOverrideObjectTwiceError(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("room:\n!room:\n!room:\n"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "already overridden")
}

// TestOverrideFieldCapturesShadow: `!obj.field:` replaces a directly-declared
// field and captures the previous value as a shadow for super().
func TestOverrideFieldCapturesShadow(t *testing.T) {
	st := mustParse(t, `
verb:
.do: what => "fallback"
take: verb
.do: what => "orig"
!take.do: what => "new"
`)
	take := st.Get("take")
	require.NotNil(t, take)
	// The direct field holds the override.
	require.Equal(t, model.KindFunction, take.Fields["do"].Kind)
	require.Equal(t, `"new"`, take.Fields["do"].Fn.Body)
	// The previous directly-declared value is captured as a shadow.
	require.NotNil(t, take.Shadow)
	require.Equal(t, `"orig"`, take.Shadow["do"].Fn.Body)
}

// TestOverrideFieldNoShadowForInheritedOrNew: overriding a field the object does
// not directly declare (it inherits it, or it is brand new) captures no shadow.
func TestOverrideFieldNoShadowForInheritedOrNew(t *testing.T) {
	st := mustParse(t, `
verb:
.do: what => "fallback"
walk: verb
!walk.do: what => "new"
!walk.brandNew: 42
`)
	walk := st.Get("walk")
	require.NotNil(t, walk)
	require.Nil(t, walk.Shadow)
	require.Equal(t, model.KindFunction, walk.Fields["do"].Kind)
	require.Equal(t, `"new"`, walk.Fields["do"].Fn.Body)
	require.Equal(t, int64(42), walk.Fields["brandNew"].Int)
}

// TestOverrideFieldUndeclaredObjectError: `!obj.field` on an undeclared object
// is an error.
func TestOverrideFieldUndeclaredObjectError(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("!ghost.field: x\n"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cannot override field on undeclared object \"ghost\"")
}

// TestOverrideFieldTwiceError: a given object.field may be overridden once.
func TestOverrideFieldTwiceError(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("room:\n.foo: 1\n!room.foo: 2\n!room.foo: 3\n"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "already overridden")
}

// TestOverrideFieldNestedDictPath overrides a value inside a nested dictionary.
func TestOverrideFieldNestedDictPath(t *testing.T) {
	st := mustParse(t, `
room:
.stock: object
!room.stock.forks: 13
`)
	room := st.Get("room")
	require.NotNil(t, room)
	stock := room.Fields["stock"]
	require.Equal(t, model.KindDict, stock.Kind)
	require.Equal(t, int64(13), stock.Dict["forks"].Int)
	// Nested dict-path overrides capture no shadow.
	require.Empty(t, room.Shadow)
}

// The parse error is rendered Rust-style with the file, line, column and a caret.
func TestParseErrorRender(t *testing.T) {
	p := New()
	// Unterminated string literal: the `"` of `.desc: "abc` sits at col 8.
	err := p.AddFile("a.grife", []byte("kitchen:\n.desc: \"abc\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "error: unterminated string literal")
	assert.Contains(t, err.Error(), "--> a.grife:2:8")
	assert.Contains(t, err.Error(), ".desc: \"abc")
	assert.Contains(t, err.Error(), "^^^^")
}

func TestParseErrorUnterminatedBlock(t *testing.T) {
	p := New()
	err := p.AddFile("a.grife", []byte("kitchen:\n.desc: open { block\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unterminated { ... } block")
	assert.Contains(t, err.Error(), "--> a.grife:2:")
}

// TestParseErrorCaretSpansToken checks that a token-oriented code-layer error
// underlines exactly the offending token (not the rest of the line). Columns
// are byte-based, so the caret run equals the token's byte width.
func TestParseErrorCaretSpansToken(t *testing.T) {
	_, err := ParseProgram(`{success: 'Вы'}`, model.Pos{File: "b.grife", Line: 1, Col: 1})
	require.Error(t, err)
	pe, ok := err.(*ParseError)
	require.True(t, ok)
	assert.Equal(t, 1, pe.Pos.Len, "the `:` token is one byte wide")

	out := renderError(err, "{success: 'Вы'}")
	// Column 9 points at the `:`; the caret line must show a single `^` there.
	assert.Contains(t, out, "--> b.grife:1:9")
	assert.Contains(t, out, "        ^")
}

func TestLeftToRightWins(t *testing.T) {
	s := mustParse(t, `
a:
.x: from-a
b:
.x: from-b
c: a, b
`)
	v, ok := s.Lookup(s.Get("c"), "x")
	require.True(t, ok)
	assert.Equal(t, "from-a", v.Str)
}
