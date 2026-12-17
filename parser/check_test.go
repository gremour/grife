package parser

import (
	"strings"
	"testing"

	"github.com/gremour/grife/model"
)

// checkOk parses and statically checks src and requires that it is valid.
func checkOk(t *testing.T, src string, lazy bool) *model.Program {
	t.Helper()
	prog, err := ParseProgram(src, model.Pos{File: "check.grife", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram(%q) error: %v", src, err)
	}
	if err := CheckProgram(prog, lazy); err != nil {
		t.Fatalf("CheckProgram(%q) unexpected error: %v", src, err)
	}
	return prog
}

// checkErr parses src and requires the static check to fail; the message must
// contain substr.
func checkErr(t *testing.T, src string, lazy bool, substr string) {
	t.Helper()
	prog, err := ParseProgram(src, model.Pos{File: "check.grife", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram(%q) error: %v", src, err)
	}
	cerr := CheckProgram(prog, lazy)
	if cerr == nil {
		t.Fatalf("CheckProgram(%q): expected error containing %q, got none", src, substr)
	}
	if !strings.Contains(cerr.Error(), substr) {
		t.Fatalf("CheckProgram(%q) error = %q, want it to contain %q", src, cerr.Error(), substr)
	}
}

func TestStaticMixedArithmetic(t *testing.T) {
	checkErr(t, `4 / 5.0`, false, "mixed arithmetic")
	checkErr(t, `4 + 5.0`, false, "mixed arithmetic")
	checkErr(t, `2 * 3.5`, false, "mixed arithmetic")
}

func TestStaticModIntOnly(t *testing.T) {
	checkErr(t, `7.5 % 2`, false, "int")
	checkOk(t, `7 % 2`, false)
}

func TestStaticMixedComparison(t *testing.T) {
	checkErr(t, `4 < 4.5`, false, "mixed comparison")
	checkErr(t, `4 == 4.0`, false, "cannot compare")
	checkOk(t, `float(4) == 4.0`, false)
}

func TestStaticHeterogeneousArray(t *testing.T) {
	checkErr(t, `[1, "two"]`, false, "heterogeneous array")
	checkOk(t, `[1, 2, 3]`, false)
	checkOk(t, `[1, none, 3]`, false)
}

func TestStaticAppendTypeMismatch(t *testing.T) {
	checkErr(t, `[1, 2].append("x")`, false, "store a string in a int[]")
	checkOk(t, `[1, 2].append(3)`, false)
	checkErr(t, `[1, 2] + ["a"]`, false, "concat")
}

func TestStaticLocalTypeFixed(t *testing.T) {
	// `x = 1` declares a local; reassigning it keeps its type.
	checkOk(t, "x = 1\nx = 2", false)
	checkOk(t, "x = 1\nx = 1 + 1", false)
	// Assigning a value of a different known type is an error.
	checkErr(t, "x = 1\nx = \"s\"", false, "cannot assign")
	// Redeclaring-or-mutating with the same type is a normal reassignment now.
	checkOk(t, "x = 1\nx = 2\nx = 3", false)
}

func TestStaticLazyMutationForbidden(t *testing.T) {
	// Inside a lazy template snippet, `.field = value` writes to the object => error.
	checkErr(t, `.note = "yes"`, true, "lazy template")
	checkErr(t, `if x { .note = "yes" }`, true, "lazy template")
	checkErr(t, `kitchen.note = "yes"`, true, "lazy template")
	// The same code is fine inside an explicit `=>` function body.
	checkOk(t, `.note = "yes"`, false)
	checkOk(t, `if x { .note = "yes" }`, false)
	// A plain local assignment is not an object mutation: allowed anywhere.
	checkOk(t, "a = 1", true)
}

func TestStaticLazySetOnObjectForbidden(t *testing.T) {
	// With known object names, `set(obj, k, v)` in a lazy template is rejected
	// statically, because it writes to a global object. Without object names the
	// static pass cannot prove the target, and it is left to the runtime guard.
	objects := map[string]bool{"kitchen": true}

	prog, err := ParseProgram(`set(kitchen, "k", 1)`, model.Pos{File: "check.grife", Line: 1, Col: 1})
	if err != nil {
		t.Fatal(err)
	}
	cerr := CheckProgramIn(prog, true, objects)
	if cerr == nil {
		t.Fatal("expected static error for set() on an object in a lazy template")
	}
	if !strings.Contains(cerr.Error(), "lazy template") {
		t.Fatalf("error = %q, want it to mention the lazy guard", cerr.Error())
	}

	// An unknown / local target is not provably an object: no static error.
	checkOkProg := func(src string) {
		p, err := ParseProgram(src, model.Pos{File: "check.grife", Line: 1, Col: 1})
		if err != nil {
			t.Fatalf("ParseProgram(%q) error: %v", src, err)
		}
		if err := CheckProgramIn(p, true, objects); err != nil {
			t.Fatalf("CheckProgramIn(%q) unexpected error: %v", src, err)
		}
	}
	checkOkProg(`set(thing, "k", 1)`)                  // unknown name, not provably an object
	checkOkProg(`set(kitchen.stock, "k", 1)`)          // arg0 is a Select (a dict value), not an object Ident
	checkOkProg(`arr = [1]` + "\n" + `append(arr, 2)`) // array ops are fine in lazy

	// set() on a known object is allowed inside an explicit `=>` function body.
	if err := CheckProgramIn(prog, false, objects); err != nil {
		t.Fatalf("set() in a mutable function should pass, got: %v", err)
	}

	// The same lazy template passes when the object-name map is absent: the
	// static pass cannot prove the target, so it defers to the runtime guard.
	if err := CheckProgramIn(prog, true, nil); err != nil {
		t.Fatalf("set() should pass without object knowledge, got: %v", err)
	}
}

func TestStaticCannotRebindGlobal(t *testing.T) {
	// A bare name that is a global object/function cannot be assigned a value:
	// only its fields can be assigned (`kitchen.knives = 10`, not `kitchen = 10`).
	objects := map[string]bool{"kitchen": true, "look": true}

	checkBad := func(src, substr string) {
		p, err := ParseProgram(src, model.Pos{File: "check.grife", Line: 1, Col: 1})
		if err != nil {
			t.Fatalf("ParseProgram(%q) error: %v", src, err)
		}
		cerr := CheckProgramIn(p, true, objects)
		if cerr == nil {
			t.Fatalf("CheckProgramIn(%q): expected error containing %q, got none", src, substr)
		}
		if !strings.Contains(cerr.Error(), substr) {
			t.Fatalf("CheckProgramIn(%q) error = %q, want it to contain %q", src, cerr.Error(), substr)
		}
	}
	checkGood := func(src string) {
		p, err := ParseProgram(src, model.Pos{File: "check.grife", Line: 1, Col: 1})
		if err != nil {
			t.Fatalf("ParseProgram(%q) error: %v", src, err)
		}
		// Use a mutable (non-lazy) context so field assignment is permitted.
		if err := CheckProgramIn(p, false, objects); err != nil {
			t.Fatalf("CheckProgramIn(%q) unexpected error: %v", src, err)
		}
	}

	// Assigning to a global object/function name is rejected.
	checkBad("kitchen = 10", "global")
	checkBad("look = 42", "global")
	// Assigning to a field of a global is fine.
	checkGood("kitchen.knives = 10")
	// Assigning to a fresh local is fine even if it is not a global.
	checkGood("kitchenCount = 10")
	// A local binding shadows a global: local is fine.
	checkGood("p = 1\np = 2")
}

func TestStaticForInVariable(t *testing.T) {
	// `for p in [1,2,3]` makes p an int; arithmetic stays int.
	checkOk(t, "for p in [1, 2, 3] {\n    s = s + p\n}", false)
	// `for i in 10` makes i an int; assigning a string to it is a type error.
	checkErr(t, "for i in 10 {\n    i = \"s\"\n}", false, "cannot assign")
}

func TestStaticBreakContinueLoopContext(t *testing.T) {
	// break/continue are only valid inside a loop.
	checkErr(t, `break`, false, "break outside a loop")
	checkErr(t, `continue`, false, "continue outside a loop")
	// They are fine inside a for body.
	checkOk(t, "for x in [1,2,3] {\n    if x == 2 { break }\n    continue\n}", false)
	checkOk(t, "for x in [1,2,3] {\n    break\n}", false)
	checkErr(t, "for x in [1,2,3] {\n    if x == 2 { break }\n}\nbreak", false, "break outside a loop")
	// Nested loops and a loop containing a grouping block still count (a
	// grouping block does not leave the loop).
	checkOk(t, "for i in 3 {\n    for j in 3 {\n        if i == j { continue }\n        break\n    }\n}", false)
	checkOk(t, "for i in 3 {\n    { continue }\n}", false)
}

func TestStaticValidSnippets(t *testing.T) {
	for _, src := range []string{
		`.knives + .forks`,
		`float(7) / float(2)`,
		`7 / 2`,
		`2 + 3 * 4`,
		`"a" + "b"`,
		`.tags + ["bright"]`,
		`if count == 1 { return "one" }`,
		`for k in kitchen.stock { sum = sum + kitchen.stock[k] }`,
		`str(count) + " items"`,
		`not done`,
		`x > 0 or y > 0`,
		`[1, 2, 3][1:2]`,
		`a[1]`,
	} {
		checkOk(t, src, false)
	}
}

// TestFinalizeFillsASTs ensures the code layer pass actually runs when a whole
// file is parsed: snippets and `=>` bodies get their ASTs and are statically
// checked, so a bad snippet fails AddFile/Finalize.
func TestFinalizeFillsASTs(t *testing.T) {
	p := New()
	err := p.AddFile("game.grife", []byte(
		"room:\n"+
			".n: @cellar\n"+
			".desc: you see { .knives + .forks } knives.\n"+
			"cellar: room\n"+
			"knives: room\n"+
			"forks: room\n"+
			".sum: { a = 1\n    b = 2\n    a + b }\n"+
			"nav: room\n"+
			"arc: args => { arg1 + arg2 }\n"))
	if err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	s, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}

	room := s.Get("room")
	tmpl, ok := room.Fields["desc"]
	if !ok || tmpl.Kind != model.KindTemplate {
		t.Fatalf("desc should be a template")
	}
	// The snippet inside `{ .knives + .forks }` must have a filled AST.
	var snippetAst *model.Program
	for _, part := range tmpl.Parts {
		if part.Block != nil {
			snippetAst = part.Block.Ast
		}
	}
	if snippetAst == nil {
		t.Fatalf("snippet .Ast should be filled after Finalize")
	}
	// A template snippet is lazy: `.sum` is a plain block, not a function.
	if sum, ok := room.Fields["sum"]; ok && sum.Kind == model.KindTemplate {
		for _, part := range sum.Parts {
			if part.Block != nil && part.Block.Ast == nil {
				t.Fatalf("multiline snippet .sum .Ast should be filled")
			}
		}
	}
	// An explicit `=>` function body gets a filled BodyAst.
	if v, ok := s.Functions()["arc"]; ok {
		if v.Fn.BodyAst == nil {
			t.Fatalf("function arc .BodyAst should be filled after Finalize")
		}
	}
}

// TestFinalizeStaticError ensures a statically-bad snippet is rejected when the
// whole file is parsed through Finalize.
func TestFinalizeStaticError(t *testing.T) {
	p := New()
	if err := p.AddFile("game.grife", []byte(
		"room:\n"+
			".bad: { 4 / 5.0 }\n")); err != nil {
		t.Fatalf("AddFile should not error at the data layer: %v", err)
	}
	_, err := p.Finalize()
	if err == nil {
		t.Fatalf("Finalize should reject mixed arithmetic inside a snippet")
	}
	if !strings.Contains(err.Error(), "mixed arithmetic") {
		t.Fatalf("Finalize error = %q, want it to mention mixed arithmetic", err.Error())
	}
}
