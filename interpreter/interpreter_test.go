package interpreter

import (
	"strings"
	"testing"

	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
)

// parseProg parses a snippet body (without outer braces) into a Program.
func parseProg(t *testing.T, src string) *model.Program {
	t.Helper()
	prog, err := parser.ParseProgram(src, model.Pos{File: "test.grife", Line: 1, Col: 1})
	if err != nil {
		t.Fatalf("ParseProgram(%q) error: %v", src, err)
	}
	return prog
}

// evalString parses and evaluates src against an empty base, returning the
// value stored in f (the snippet result) as the interpreter reports it, plus
// the debug list.
func evalString(t *testing.T, src string) (string, []string, error) {
	t.Helper()
	st := model.NewState()
	prog := parseProg(t, src)
	v, dbg, _, err := Evaluate(st, nil, prog, true)
	if err != nil {
		return "", dbg, err
	}
	return fmtValue(v), dbg, nil
}

func fmtValue(v *model.Value) string {
	rt := &runtime{st: model.NewState(), dbg: nil}
	s, err := rt.toString(v)
	if err != nil {
		return "<err:" + err.Error() + ">"
	}
	return s
}

// evalState rounds up a grife source file into a State and evaluates the given
// snippet body in the context of the named object.
func evalState(t *testing.T, grife string, obj string, snippet string, lazy bool) (string, []string, error) {
	t.Helper()
	p := parser.New()
	if err := p.AddFile("game.grife", []byte(grife)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	var base *model.Object
	if obj != "" {
		base = st.Get(obj)
	}
	prog := parseProg(t, snippet)
	v, dbg, _, err := Evaluate(st, base, prog, lazy)
	if err != nil {
		return "", dbg, err
	}
	return fmtValue(v), dbg, nil
}

// evalStatePrint is evalState returning the printed-output buffer too.
func evalStatePrint(t *testing.T, grife, obj, snippet string, lazy bool) (string, []string, error) {
	t.Helper()
	p := parser.New()
	if err := p.AddFile("game.grife", []byte(grife)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	var base *model.Object
	if obj != "" {
		base = st.Get(obj)
	}
	prog := parseProg(t, snippet)
	v, _, prt, err := Evaluate(st, base, prog, lazy)
	if err != nil {
		return "", prt, err
	}
	return fmtValue(v), prt, nil
}

func expect(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestEvalLiteralsAndArithmetic(t *testing.T) {
	for src, want := range map[string]string{
		`2 + 3 * 4`:         "14",
		`7 / 2`:             "3",
		`7 % 2`:             "1",
		`float(7)/float(2)`: "3.5",
		`2 - 5`:             "-3",
		`-3 + 2`:            "-1",
		`"a" + "b"`:         "ab",
		`1`:                 "1",
		`3.5`:               "3.5",
		`true`:              "true",
		`none`:              "none",
		`"abc"`:             "abc",
	} {
		got, _, err := evalString(t, src)
		if err != nil {
			t.Errorf("eval %q: %v", src, err)
			continue
		}
		expect(t, got, want)
	}
}

func TestEvalComparisonsAndLogic(t *testing.T) {
	for src, r := range map[string]bool{
		`4 < 5`:           true,
		`5 <= 5`:          true,
		`4 > 5`:           false,
		`"a" < "b"`:       true,
		`2 == 2`:          true,
		`2 != 3`:          true,
		`true and false`:  false,
		`true or false`:   true,
		`not false`:       true,
		`1 < 2 and 3 > 2`: true,
	} {
		got, _, err := evalString(t, src)
		if err != nil {
			t.Errorf("eval %q: %v", src, err)
			continue
		}
		rw := "true"
		if !r {
			rw = "false"
		}
		expect(t, got, rw)
	}
}

func TestEvalConditionals(t *testing.T) {
	got, _, err := evalString(t, `if 1 < 2 { "yes" } else { "no" }`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "yes")
}

func TestEvalTernary(t *testing.T) {
	got, _, err := evalString(t, `3 > 2 ? "big" : "small"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "big")

	// A `none` condition is falsy: the else-branch runs.
	got, _, err = evalString(t, `none ? "a" : "b"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "b")

	// A non-none, non-false condition (here an int) is truthy.
	got, _, err = evalString(t, `3 ? "a" : "b"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "a")
}

func TestEvalTruthiness(t *testing.T) {
	for src, want := range map[string]string{
		`if none { "a" } else { "b" }`:   "b",
		`if false { "a" } else { "b" }`:  "b",
		`if true { "a" } else { "b" }`:   "a",
		`if 5 { "a" } else { "b" }`:      "a",
		`if 0 { "a" } else { "b" }`:      "a", // non-zero/non-empty not needed: 0 is truthy too
		`if "text" { "a" } else { "b" }`: "a",
		`if "" { "a" } else { "b" }`:     "a", // empty string is truthy (not none/false)
		`5 ? "a" : "b"`:                  "a",
		`false ? "a" : "b"`:              "b",
		`not none`:                       "true",
		`not false`:                      "true",
		`not 5`:                          "false",
		`not "x"`:                        "false",
		`none and true`:                  "false",
		`5 and 7`:                        "true",
		`none or 7`:                      "true",
		`false or "hello"`:               "true",
	} {
		got, _, err := evalString(t, src)
		if err != nil {
			t.Errorf("eval %q: %v", src, err)
			continue
		}
		expect(t, got, want)
	}
}

func TestEvalForIn(t *testing.T) {
	// Sum of an array via for-in.
	got, _, err := evalString(t, `s = 0
for x in [1,2,3] {
    s = s + x
}
s`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "6")

	// For-in over an integer 0..9 with break at 3.
	got, _, err = evalString(t, `s = ""
for x in 10 {
    if x == 3 { break }
    s = s + str(x)
}
s`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "012")

	// `for x in none` is an empty loop: an undeclared collection iterates 0 times.
	got, _, err = evalString(t, `s = ""
for x in none {
    s = s + str(x)
}
s`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "")
}

func TestEvalForCond(t *testing.T) {
	validate := func(s string) {
		got, _, err := evalString(t, s)
		if err != nil {
			t.Fatal(err)
		}
		expect(t, got, "321")
	}
	validate(`i = 3
out = ""
for i > 0 {
    out = out + str(i)
    i = i - 1
}
out`)
	// `for none { }` exits immediately (none is falsy).
	got, _, err := evalString(t, `for none { a = 1 } ; "ok"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "ok")
}

func TestEvalArrays(t *testing.T) {
	for src, want := range map[string]string{
		`[1,2,3][1]`:          "2",
		`[1,2,3] + [4]`:       "[1, 2, 3, 4]",
		`[1,2] + 3`:           "[1, 2, 3]",
		`[1,2,3][0:2]`:        "[1, 2]",
		`len([1,2,3])`:        "3",
		`["a","b"].join("|")`: "a|b",
	} {
		got, _, err := evalString(t, src)
		if err != nil {
			t.Errorf("eval %q: %v", src, err)
			continue
		}
		expect(t, got, want)
	}
}

func TestEvalAppendMutates(t *testing.T) {
	// append mutates and returns the array; the field value changes.
	got, _, err := evalString(t, `a = [1,2]
b = a.append(3)
str(b)`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "[1, 2, 3]")
}

func TestEvalStringsMethods(t *testing.T) {
	for src, want := range map[string]string{
		`"Kitchen".startsWith("Kit")`: "true",
		`"Kitchen".contains("en")`:    "true",
		`"Kitchen".endsWith("en")`:    "true",
		`"a b c".split(" ")[1]`:       "b",
	} {
		got, _, err := evalString(t, src)
		if err != nil {
			t.Errorf("eval %q: %v", src, err)
			continue
		}
		expect(t, got, want)
	}
}

func TestEvalFunctions(t *testing.T) {
	// A function read from a field and called with an argument.
	grife := "obj:\n.f: a => a + 1\n"
	got, _, err := evalState(t, grife, "obj", `.f(41)`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "42")
}

func TestEvalTopLevelFunction(t *testing.T) {
	grife := "double: x => x * 2\n"
	got, _, err := evalState(t, grife, "", `double(21)`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "42")
}

func TestEvalMutatingFunction(t *testing.T) {
	// An explicit function may mutate the state via `.field =`.
	grife := "kitchen:\n.last: 0\n.inc: () => { .last = .last + 1 }\n"
	got, _, err := evalState(t, grife, "kitchen", `.inc()
.last`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "1")
}

func TestEvalLazyCannotMutateThroughCalledFunction(t *testing.T) {
	// The read-only guard is transitive: a lazy template snippet must not mutate
	// the state even by calling a mutating `=>` function. The explicit function
	// itself may mutate when invoked from a mutable context (covered by
	// TestEvalMutatingFunction); here it is invoked lazily and must be rejected.
	grife := "kitchen:\n.last: 0\n.inc: () => { .last = .last + 1 }\n"
	_, _, err := evalState(t, grife, "kitchen", `.inc()`, true)
	if err == nil {
		t.Fatal("expected a lazy-mutation error", err)
	}
	if !strings.Contains(err.Error(), "lazy") {
		t.Fatalf("error %q does not mention the lazy guard", err.Error())
	}
}

func TestEvalIndexSet(t *testing.T) {
	// `obj["k"] = v` writes to an object/dict/array and returns the value; a
	// subsequent read sees the new value. Runs in a mutable (non-lazy) context.
	grife := "stock:\n.a: 1\n.b: 2\narr:\n"
	got, _, err := evalState(t, grife, "", `stock["lib"] = 5
stock["lib"]`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "5")
}

func TestEvalIndexSetArray(t *testing.T) {
	// Array element mutation via index: updates in place and returns the value.
	got, _, err := evalString(t, `x = [1, 2, 3]
x[1] = 9
x[1]`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "9")
}

func TestEvalIndexSetArrayTypeMismatch(t *testing.T) {
	// Storing the wrong element type into a typed array is a runtime error.
	_, _, err := evalString(t, `x = [1, 2, 3]
x[1] = "boom"`)
	if err == nil {
		t.Fatal("expected a type error")
	}
	if !strings.Contains(err.Error(), "cannot store") {
		t.Fatalf("error %q does not mention the type mismatch", err.Error())
	}
}

func TestEvalIndexSetOutOfRange(t *testing.T) {
	_, _, err := evalString(t, `x = [1, 2, 3]
x[9] = 1`)
	if err == nil {
		t.Fatal("expected an out-of-range error")
	}
	if !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("error %q does not mention out of range", err.Error())
	}
}

func TestEvalIndexSetLazyForbidden(t *testing.T) {
	// Writing an index in a lazy template snippet is rejected statically; via a
	// direct runtime call (no static pass here) it must still be blocked by the
	// interpreter backstop.
	grife := "stock:\n.a: 1\n"
	_, _, err := evalState(t, grife, "stock", `stock["b"] = 2`, true)
	if err == nil {
		t.Fatal("expected a lazy-write error")
	}
	if !strings.Contains(err.Error(), "lazy") {
		t.Fatalf("error %q does not mention the lazy guard", err.Error())
	}
}

func TestEvalReflectionAndClone(t *testing.T) {
	grife := "stock:\n.a: 5\n.b: 2\nroom:\n.name: \"x\"\n"
	// get/set/keys/contains over a dictionary object.
	got, _, err := evalState(t, grife, "stock", `get(stock, "a")`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "5")
	got, _, err = evalState(t, grife, "stock", `contains(stock, "b")`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true")
	got, _, err = evalState(t, grife, "stock", `set(stock, "c", 9)
get(stock, "c")`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "9")
}

func TestEvalDebugAndBuiltin(t *testing.T) {
	got, dbg, err := evalString(t, `debug("hello")
"done"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "done")
	if len(dbg) != 1 || dbg[0] != "hello" {
		t.Fatalf("debug buffer = %v, want [hello]", dbg)
	}
	// builtin.len escape reaches the real built-in.
	got, _, err = evalString(t, `len = "abc"
builtin.len(len)`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "3")
}

// evalPrintString is evalString that also returns the printed-output buffer.
func evalPrintString(t *testing.T, src string) (string, []string, error) {
	t.Helper()
	st := model.NewState()
	prog := parseProg(t, src)
	v, _, prt, err := Evaluate(st, nil, prog, true)
	if err != nil {
		return "", prt, err
	}
	return fmtValue(v), prt, nil
}

func TestEvalPrint(t *testing.T) {
	// The print() built-in feeds the printed-output buffer (unlike debug()).
	got, prt, err := evalPrintString(t, `print("one")
print("two")
"final"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "final")
	if len(prt) != 2 || prt[0] != "one" || prt[1] != "two" {
		t.Fatalf("print buffer = %v, want [one two]", prt)
	}
}

func TestEvalBareStringPrint(t *testing.T) {
	// A bare string literal statement (not the trailing return) is sugar for
	// print(): it lands in the printed buffer instead of being discarded.
	got, prt, err := evalPrintString(t, `"first line"
"second line"
result = "this is returned"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "this is returned")
	if len(prt) != 2 || prt[0] != "first line" || prt[1] != "second line" {
		t.Fatalf("print buffer = %v, want [first line second line]", prt)
	}
}

func TestEvalBareStringIsReturnWhenLast(t *testing.T) {
	// The final bare string is the implicit return value, not a print.
	got, prt, err := evalPrintString(t, `"the result"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "the result")
	if len(prt) != 0 {
		t.Fatalf("print buffer = %v, want empty", prt)
	}
}

func TestEvalPrintFromHelperFunction(t *testing.T) {
	// A bare string inside a `=>` helper (not its return value) is collected as
	// printed output and propagates up through a call, even though the helper's
	// value is what its caller sees.
	grife := "room:\n.d: => {\n  \"helper line\"\n  \"helper result\"\n}\n"
	got, prt, err := evalStatePrint(t, grife, "room", "room.d()", false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "helper result")
	if len(prt) != 1 || prt[0] != "helper line" {
		t.Fatalf("print buffer = %v, want [helper line]", prt)
	}
}

func TestEvalCallResultPrints(t *testing.T) {
	// An intermediate *call* that returns a string (not just a string literal)
	// is printed: the value is unassigned, so it is sugar for print(...).
	grife := "room:\n.d: => { \"called result\" }\n"
	got, prt, err := evalStatePrint(t, grife, "room", `room.d()
"final"`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "final")
	if len(prt) != 1 || prt[0] != "called result" {
		t.Fatalf("print buffer = %v, want [called result]", prt)
	}
}

func TestEvalAssignmentDoesNotPrint(t *testing.T) {
	// An assignment's string value is consumed by the assignment, so it must
	// not be printed by the implicit-print sugar.
	grife := "room:\nroom0: room\n"
	got, prt, err := evalStatePrint(t, grife, "room", `x = "assigned"
"final"`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "final")
	if len(prt) != 0 {
		t.Fatalf("print buffer = %v, want empty (assignment must not print)", prt)
	}
}

func TestEvalIfBranchStringPrints(t *testing.T) {
	// An `if` whose chosen branch value is a string prints in a non-final
	// position (it is an unassigned string value).
	grife := "room:\nroom0: room\n"
	got, prt, err := evalStatePrint(t, grife, "room", `if room0 { "branch note" }
"final"`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "final")
	if len(prt) != 1 || prt[0] != "branch note" {
		t.Fatalf("print buffer = %v, want [branch note]", prt)
	}
}

// TestEvalIfEndingInAssignmentDoesNotPrint checks the implicit-print escape
// hatch: an `if` whose chosen branch *ends in an assignment* must not print the
// assigned value. The value was consumed by the assignment, so it is not a bare
// string (regression for a `name_pr`-style artifact in `stdru.rn`).
func TestEvalIfEndingInAssignmentDoesNotPrint(t *testing.T) {
	grife := "room:\nroom0: room\n"
	got, prt, err := evalStatePrint(t, grife, "room", `if room0 { cased = "name_pr" }
"final"`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "final")
	if len(prt) != 0 {
		t.Fatalf("print buffer = %v, want empty (if ending in assignment must not print)", prt)
	}
}

// TestEvalCannotRebindGlobal verifies the runtime declare-or-assign guard: a
// bare name that is a global object/function cannot be reassigned a value —
// only its fields may be assigned (`kitchen.knives = 10`, not `kitchen = 10`).
func TestEvalCannotRebindGlobal(t *testing.T) {
	grife := "kitchen:\n.knives: 3\nmove: => { 1 }\n"
	// Assigning to a bare global object name is rejected.
	if _, _, err := evalState(t, grife, "", `kitchen = 10`, false); err == nil {
		t.Fatal("expected an error assigning to a global object name")
	} else if !strings.Contains(err.Error(), "only its fields") {
		t.Fatalf("error %q does not mention the field-only guard", err.Error())
	}
	// Assigning to a bare global function name is rejected too.
	if _, _, err := evalState(t, grife, "", `move = 10`, false); err == nil {
		t.Fatal("expected an error assigning to a global function name")
	} else if !strings.Contains(err.Error(), "only its fields") {
		t.Fatalf("error %q does not mention the field-only guard", err.Error())
	}
	// Assigning a *field* of a global is fine and mutates in place.
	if got, _, err := evalState(t, grife, "kitchen", `kitchen.knives = 10`, false); err != nil {
		t.Fatalf("assigning a global field: %v", err)
	} else if got != "10" {
		t.Fatalf("kitchen.knives = %q, want 10", got)
	}
	// A fresh local with an unused name still declares normally.
	if got, _, err := evalState(t, grife, "", `kitchenCount = 42`, false); err != nil {
		t.Fatalf("fresh local declare: %v", err)
	} else if got != "42" {
		t.Fatalf("kitchenCount = %q, want 42", got)
	}
}

func TestEvalClone(t *testing.T) {
	grife := "room:\n.name: \"before\"\n"
	got, _, err := evalState(t, grife, "", `s = clone(room)
set(s, "name", "after")
get(s, "name")`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "after")
	// The original is unaffected.
	got2, _, err := evalState(t, grife, "", `get(room, "name")`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got2, "before")
}

// TestEvalCloneTemplateFromDict reads a template field back out of a cloned
// dict. The template's `.x` fragments must resolve against the object it was
// copied from (the clone source), not against a nil base.
func TestEvalCloneTemplateFromDict(t *testing.T) {
	grife := "kitchen:\n.name: \"The Den\"\n.desc: You are in {.name}.\n"
	got, _, err := evalState(t, grife, "kitchen", `s = clone(kitchen)
s.desc`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "You are in The Den.")
}

// TestEvalCloneInheritsAndInstance locks in clone semantics: a clone is a new
// object with its own ID that copies the source's OWN fields and keeps the
// source's PARENT chain by reference. Editing the source's own fields does not
// affect existing instances, but editing an inherited (parent) field does.
func TestEvalCloneInheritsAndInstance(t *testing.T) {
	grife := "item:\n.movable: true\nammo: item\n.name: \"патрон\"\n.uses: 5\n"
	// The clone carries the copied own fields and the inherited parent ones.
	got, _, err := evalState(t, grife, "", `a = clone(ammo)
str(a.name) + "/" + str(a.uses) + "/" + str(a.movable)`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "патрон/5/true")
	// It inherits the parent chain (item), not the source itself (ammo).
	got, _, err = evalState(t, grife, "", `a = clone(ammo)
str(a.inherits(item)) + "/" + str(a.inherits(ammo))`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true/false")
	// Changing the source's OWN fields does not affect an existing instance.
	got, _, err = evalState(t, grife, "", `a = clone(ammo)
set(ammo, "uses", 99)
a.uses`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "5")
	// Changing an inherited (parent) field does affect it: inheritance is a ref.
	got, _, err = evalState(t, grife, "", `a = clone(ammo)
set(item, "movable", false)
a.movable`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "false")
}

// TestEvalDeepCloneBreaksInheritance locks in deep_clone semantics: a fully
// independent snapshot that resolves the merged field map and drops all parents.
func TestEvalDeepCloneBreaksInheritance(t *testing.T) {
	grife := "item:\n.movable: true\nammo: item\n.name: \"патрон\"\n.uses: 5\n"
	// Merged fields resolved (inherited included); no parent chain remains.
	got, _, err := evalState(t, grife, "", `d = deep_clone(ammo)
str(d.movable) + "/" + str(d.inherits(item))`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true/false")
	// It is a snapshot: later edits to the source (own or inherited) do not leak.
	got, _, err = evalState(t, grife, "", `d = deep_clone(ammo)
set(ammo, "uses", 99)
set(item, "movable", false)
str(d.uses) + "/" + str(d.movable)`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "5/true")
}

// TestEvalCloneUniqueIdsAndInventory models the ammo-in-inventory scenario:
// cloning a template in a loop yields distinct, independent instances, each
// addressed by a unique generated ID (base + next free N).
func TestEvalCloneUniqueIdsAndInventory(t *testing.T) {
	grife := "item:\nammo: item\n.name: \"патрон\"\n"
	// The generated IDs are unique and non-colliding.
	got, _, err := evalState(t, grife, "", `a = clone(ammo)
b = clone(ammo)
c = clone(ammo)
str(a) + "," + str(b) + "," + str(c)`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "ammo1,ammo2,ammo3")

	// Build an inventory of five clones in a loop; each is a distinct reference.
	got, _, err = evalState(t, grife, "", `inv = []
i = 0
for i < 5 {
    inv.append(clone(ammo))
    i = i + 1
}
len(inv)`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "5")

	// The instances are distinct (different IDs) but share the display name, so
	// they can be grouped by name (e.g. "5 патронов") at presentation time.
	got, _, err = evalState(t, grife, "", `inv = []
inv.append(clone(ammo))
inv.append(clone(ammo))
str(inv[0].name) + "/" + str(inv[0] == inv[1])`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "патрон/false")
}

// TestEvalCloneObjectLazyForbidden locks in the read-only guard: creating an
// object via `object`/`clone(obj)`/`deep_clone(obj)` is rejected from a lazy
// template snippet, while cloning a plain value stays allowed.
func TestEvalCloneObjectLazyForbidden(t *testing.T) {
	grife := "item:\nammo: item\n"
	if _, _, err := evalState(t, grife, "", `object`, true); err == nil {
		t.Fatal("expected an error: `object` in a lazy snippet")
	}
	if _, _, err := evalState(t, grife, "", `clone(ammo)`, true); err == nil {
		t.Fatal("expected an error: `clone(obj)` in a lazy snippet")
	}
	if _, _, err := evalState(t, grife, "", `deep_clone(ammo)`, true); err == nil {
		t.Fatal("expected an error: `deep_clone(obj)` in a lazy snippet")
	}
	// Cloning a non-object value is a plain copy and stays fine in a lazy snippet.
	if got, _, err := evalState(t, grife, "", `clone([1,2])`, true); err != nil {
		t.Fatalf("value clone in a lazy snippet: %v", err)
	} else {
		expect(t, got, "[1, 2]")
	}
}

func TestEvalDeepEquals(t *testing.T) {
	got, _, err := evalString(t, `deep_equals([1,2], [1,2])`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true")
	got, _, err = evalString(t, `[1,2] == [1,2]`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "false") // reference equality for arrays
}

// TestEvalDotSelf locks in the behaviour of a bare `.`: within a snippet/function
// running on an object it evaluates to a reference to that object, so it can be
// passed as a value (e.g. a direction verb passing itself to go.do).
func TestEvalDotSelf(t *testing.T) {
	grife := "verb:\n.field: n\n.id: \"north\"\nsub: what => what.field + what.id\n"
	// `.` inside a snippet whose base is `verb` is a reference to `verb`.
	got, _, err := evalState(t, grife, "verb", `sub(.)`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "nnorth")

	// `.` is a reference: it can be indexed like any object field.
	got, _, err = evalState(t, grife, "verb", `.["id"]`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "north")
}

func TestEvalCallLiteralField(t *testing.T) {
	// A field holding a literal (not a function) can be called with `()`: the
	// call yields the literal value itself.
	grife := "room:\nkitchen: room\n.title: \"Кухня\"\n.count: 5\n"
	got, _, err := evalState(t, grife, "kitchen", `kitchen.title()`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "Кухня")
	got, _, err = evalState(t, grife, "kitchen", `kitchen.count()`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "5")
}

func TestEvalIsFunction(t *testing.T) {
	grife := "obj:\n.f: x => x\n.t: \"text\"\n"
	// A `=>` field is a function; a literal field is not; missing is not.
	got, _, err := evalState(t, grife, "obj", `is_function(obj.f)`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true")
	got, _, err = evalState(t, grife, "obj", `is_function(obj.t)`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "false")
	got, _, err = evalState(t, grife, "obj", `is_function(obj.missing)`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "false")
	// is_array composes with is_function: a string stays a non-function.
	got, _, err = evalState(t, grife, "obj", `is_function("a string")`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "false")
}

func TestEvalTypeTools(t *testing.T) {
	for src, want := range map[string]string{
		`type_of(3)`:      "int",
		`type_of(3.0)`:    "float",
		`type_of("x")`:    "string",
		`type_of([1,2])`:  "int",
		`is_array([1,2])`: "true",
		`is_array("x")`:   "false",
		`int(3.9)`:        "3",
		`int("42")`:       "42",
		`float(2)`:        "2",
		`str(5)`:          "5",
		`bool(1)`:         "true",
		`bool(0)`:         "false",
		`bool("")`:        "false",
		`sum([1,2,3])`:    "6",
		`arr(5)`:          "[5]",
		`arr("x")`:        "[x]",
		`arr([1])`:        "[1]",
		// none passes through unchanged (an undeclared field stays detectable)
		`arr(none)`: "none",
		// an array value is returned unchanged, so mutation through it is also fine
		`len(arr(7))`:        "1",
		`len(none)`:          "0",
		`arr(7)[0]`:          "7",
		`is_array(arr(7))`:   "true",
		`is_array(arr([1]))`: "true",
		`arr(7) + [8]`:       "[7, 8]",
	} {
		got, _, err := evalString(t, src)
		if err != nil {
			t.Errorf("eval %q: %v", src, err)
			continue
		}
		expect(t, got, want)
	}
}

func TestEvalFindByAncestor(t *testing.T) {
	grife := "verb:\n.names: []\ngo: verb\nlook: verb\nroom:\n"
	// find_by_ancestor now yields references (not id-strings), so an element can
	// be used as an object: `.inherits()` works on it.
	got, _, err := evalState(t, grife, "", `find_by_ancestor(verb)[0].inherits(verb)`, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "true" {
		t.Fatalf("find_by_ancestor element is not a usable ref: %q", got)
	}
	got, _, err = evalState(t, grife, "", `find_by_ancestor(verb)`, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "go") || !strings.Contains(got, "look") {
		t.Fatalf("find_by_ancestor result = %q, want it to contain go and look", got)
	}
}

// TestEvalID checks the `id(obj)` builtin: the string identifier of a ref, the
// per-object mirror of find_by_ancestor/get_all_objects (which yield refs).
func TestEvalID(t *testing.T) {
	grife := "room:\nkitchen: room\n"
	got, _, err := evalState(t, grife, "", `id(find_by_ancestor(room)[0])`, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "kitchen" {
		t.Fatalf("id(find_by_ancestor(room)[0]) = %q, want kitchen", got)
	}
}

// TestEvalInherits checks the reserved object method `obj.inherits(proto)`.
func TestEvalInherits(t *testing.T) {
	grife := `room:
kitchen: room
surface:
table: surface
`
	cases := []struct{ snippet, want string }{
		{`table.inherits(surface)`, "true"}, // direct parent
		{`kitchen.inherits(room)`, "true"},  // inherited via one level
		{`table.inherits(room)`, "false"},   // unrelated class
		{`room.inherits(room)`, "false"},    // an object does not inherit itself
	}
	for _, c := range cases {
		got, _, err := evalState(t, grife, "", c.snippet, true)
		if err != nil {
			t.Fatalf("eval %q: %v", c.snippet, err)
		}
		expect(t, got, c.want)
	}
}

func TestEvalStringifyErrors(t *testing.T) {
	// Mixed arithmetic is a runtime error (static check not applied here).
	_, _, err := evalString(t, `4 / 5.0`)
	if err == nil {
		t.Fatal("expected error for mixed arithmetic at runtime")
	}
}

// TestEvalGetAllObjects checks get_all_objects returns every object as a ref.
func TestEvalGetAllObjects(t *testing.T) {
	grife := "room:\nkitchen: room\nsurface:\ntable: surface\n"
	got, _, err := evalState(t, grife, "", `get_all_objects()`, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"room", "kitchen", "surface", "table"} {
		if !strings.Contains(got, want) {
			t.Fatalf("get_all_objects result = %q, want it to contain %q", got, want)
		}
	}
}

// TestEvalDeclineRu checks decline_ru produces real Russian case forms and
// honours an explicit gender / a guessed part of speech.
func TestEvalDeclineRu(t *testing.T) {
	grife := "room:\nkitchen: room\n.name: кухня\n"
	cases := []struct{ expr, want string }{
		// feminine noun, gender guessed from the ending
		{`decline_ru("кухня", "rod")`, "кухни"},
		{`decline_ru(kitchen.name, "dat")`, "кухне"},
		{`decline_ru(kitchen.name, "tv")`, "кухней"},
		{`decline_ru(kitchen.name, "pr")`, "кухне"},
		// the nominative is the base form: "im" returns the word unchanged
		{`decline_ru("кухня", "im")`, "кухня"},
		// masculine noun with explicit gender
		{`decline_ru("стол", "rod", "m")`, "стола"},
		{`decline_ru("стол", "tv", "m")`, "столом"},
		{`decline_ru("ключ", "rod", "m")`, "ключа"},
		{`decline_ru("ключ", "tv", "m")`, "ключом"},
		// adjective detected by its ending ("ый" -> hard masculine)
		{`decline_ru("дубовый", "rod")`, "дубового"},
		{`decline_ru("дубовый", "pr")`, "дубовом"},
		// feminine adjective ("ая")
		{`decline_ru("деревянная", "rod")`, "деревянной"},
		{`decline_ru("деревянная", "vin")`, "деревянную"},
		// animacy: an animate masculine noun takes the genitive in the
		// accusative; the inanimate form stays the nominative.
		{`decline_ru("волк", "vin")`, "волк"},
		{`decline_ru("волк", "vin", "m", true)`, "волка"},
		{`decline_ru("конь", "vin", "m", true)`, "коня"},
		// animate masculine adjective: accusative = genitive form
		{`decline_ru("серый", "vin", "m", true)`, "серого"},
		{`decline_ru("дубовый", "vin", "m", true)`, "дубового"},
		// anima = none/false leaves the default inanimate behaviour.
		{`decline_ru("волк", "vin", "m", false)`, "волк"},
	}
	for _, c := range cases {
		got, _, err := evalState(t, grife, "", c.expr, true)
		if err != nil {
			t.Fatalf("decline_ru(%s): %v", c.expr, err)
		}
		if got != c.want {
			t.Fatalf("decline_ru(%s) = %q, want %q", c.expr, got, c.want)
		}
	}
	// An invalid gender is an error.
	if _, _, err := evalState(t, grife, "", `decline_ru("стол", "rod", "x")`, true); err == nil {
		t.Fatal("decline_ru with a bad gender should error")
	}
}

// TestEvalConstant verifies a top-level named constant resolves by name in a
// snippet, including as an argument to a call (the case-code use case).
func TestEvalConstant(t *testing.T) {
	grife := "VIN = vin\nroom:\n.name: ключ\n"
	// A bare constant reference yields its value.
	got, _, err := evalState(t, grife, "", "VIN", true)
	if err != nil {
		t.Fatalf("constant reference: %v", err)
	}
	if got != "vin" {
		t.Fatalf("VIN = %q, want \"vin\"", got)
	}
	// Constants flow through calls and into decline_ru.
	got, _, err = evalState(t, grife, "", `decline_ru("стол", VIN)`, false)
	if err != nil || got != "стол" {
		t.Fatalf("decline_ru with constant = %q, err=%v", got, err)
	}
	// An uppercase/lowercase constant and a local shadow both resolve.
	got, _, err = evalState(t, grife, "", `VIN = "x"; VIN + VIN`, false)
	if err != nil || got != "xx" {
		t.Fatalf("local shadow = %q, err=%v", got, err)
	}
}

func TestEvalReturnInLoop(t *testing.T) {
	// A `return` inside a `for` aborts the loop and the function.
	got, _, err := evalString(t, `for x in [1,2,3] {
    if x == 2 { return "hit" }
}
"miss"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "hit")
}

func TestEvalContinueInLoop(t *testing.T) {
	// `continue` skips to the next iteration.
	got, _, err := evalString(t, `s = ""
for x in [1,2,3,4] {
    if x % 2 == 0 { continue }
    s = s + str(x)
}
s`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "13")
}

func TestEvalForInDict(t *testing.T) {
	grife := "stock:\n.a: 1\n.b: 2\n.c: 3\n"
	got, _, err := evalState(t, grife, "stock", `sum = 0
for k in stock {
    sum = sum + stock[k]
}
sum`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "6")
}

func TestEvalArrayRemoveMethods(t *testing.T) {
	got, _, err := evalString(t, `a = [1,2,3]
a.removeAt(0)
a.insertAt(1, 9)
a.remove(9)
str(a)`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "[2, 3]")
}

func TestEvalBaseFieldRead(t *testing.T) {
	grife := "kitchen:\n.knives: 3\n.forks: 10\n"
	got, _, err := evalState(t, grife, "kitchen", `.knives + .forks`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "13")
}

func TestEvalArrayRemoveBool(t *testing.T) {
	// remove returns true when the element was present and removes it, false
	// when the array did not contain the value.
	got, _, err := evalString(t, `a = [1,2,3]
b = a.remove(2)
c = a.remove(9)
str(b) + " " + str(c) + " " + str(a)`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true false [1, 3]")
}

func TestEvalInArray(t *testing.T) {
	got, _, err := evalString(t, `a = [1,2,3]
str(2 in a) + " " + str(9 in a)`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true false")
}

func TestEvalInSingleValue(t *testing.T) {
	// A lone non-array value on the right of `in` is treated as a one-element
	// array: `x in v` behaves like `x in [v]`. Numbers, strings and refs all
	// work; a ref compared to itself (or an equal ref) is a match.
	// `"field" in obj` still checks the field (not membership in a single ref),
	// so `"desc" in kitchen` is true via the field lookup.
	got, _, err := evalState(t,
		"kitchen:\n.desc: \"Кухня\"\nhall:\n.name: холл\n",
		"kitchen",
		`a = 5
str(5 in a) + " " + str(6 in a) + " " + str("x" in "x") + " " + str(hall in hall) + " " + str("desc" in kitchen)`,
		true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true false true true true")
}

func TestEvalMutationsCoerceSingleValue(t *testing.T) {
	// A collection-mutation method on a lone (non-array) value wraps it in a
	// one-element array, applies the mutation, and writes the result back to the
	// receiver's lvalue. A field declared as `.inv: @ref` is promoted to an
	// array on the first mutation, persisting across calls.
	grife := `room:
player: *player
.location: @room
.inv: @finger
finger:
.name: палец
goat:
.name: коза
*player:
.inv: []
`
	got, _, err := evalState(t, grife, "player",
		`player.inv.append(goat)
s = str(len(player.inv))
removed = player.inv.remove(finger)
s + " " + str(removed) + " " + str(len(player.inv))`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "2 true 1")
}

func TestEvalNotIn(t *testing.T) {
	got, _, err := evalString(t, `a = [1,2,3]
str(2 not in a) + " " + str(9 not in a)`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "false true")
}

func TestEvalNotInPrecedence(t *testing.T) {
	// `in`/`not in` bind tighter than `and`: `x not in a and y in a`.
	got, _, err := evalString(t, `a = [1,2,3]
str(9 not in a and 1 in a)`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true")
}

func TestEvalInObjectField(t *testing.T) {
	// `"field" in obj` reports whether the object carries the field.
	got, _, err := evalState(t, "kitchen:\n.desc: \"Кухня\"\n", "kitchen",
		`str("desc" in kitchen) + " " + str("knives" in kitchen)`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true false")
}

func TestEvalInDict(t *testing.T) {
	// `key in dict` reports whether the key is present in the dictionary.
	got, _, err := evalState(t, "", "",
		`d = object
d["a"] = 1
str("a" in d) + " " + str("b" in d)`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "true false")
}

func TestEvalInNone(t *testing.T) {
	// Reading an undeclared collection field yields none; `in` on none is false.
	got, _, err := evalState(t, "kitchen:\n.desc: \"Кухня\"\n", "kitchen",
		`str(1 in kitchen.missing) + " " + str("x" in kitchen.missing)`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "false false")
}

func TestEvalSemicolonSeparator(t *testing.T) {
	// `;` separates commands on one line, exactly like a newline.
	got, _, err := evalString(t, `s = 0; s = s + 1; s = s + 2; s`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "3")
}

func TestEvalSemicolonInsideBraces(t *testing.T) {
	got, _, err := evalString(t, `s = 0
for x in [1,2,3] { s = s + x; }
s`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "6")
}

func TestEvalReturnBareWithSemicolon(t *testing.T) {
	got, _, err := evalString(t, `for x in [1,2,3] {
    if x == 1 { return; }
}
"after"`)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "none")
}

func TestEvalTemplateField(t *testing.T) {
	// A field whose value is an interpolated (unquoted) string is folded into a
	// finished string when read: `A cosy room with {.knives + .forks} utensils.`
	grife := "kitchen:\n.knives: 3\n.forks: 10\n.report: A cosy room with {.knives + .forks} utensils.\n"
	got, _, err := evalState(t, grife, "kitchen", `.report`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "A cosy room with 13 utensils.")
}

func TestEvalTemplateViaSelect(t *testing.T) {
	// The same template read through an object-qualified path also renders.
	grife := "kitchen:\n.knives: 3\n.report: There are {.knives} knives.\n"
	got, _, err := evalState(t, grife, "kitchen", `kitchen.report`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "There are 3 knives.")
}

func TestEvalTemplateViaIndex(t *testing.T) {
	grife := "kitchen:\n.note: Value is {2 + 3}.\n"
	got, _, err := evalState(t, grife, "kitchen", `kitchen["note"]`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "Value is 5.")
}

func TestEvalTemplateUsesObjectBase(t *testing.T) {
	// `{ .name }` inside a template resolves against the object the field lives
	// on (here, kitchen), not the snippet's base.
	grife := "kitchen:\n.name: \"The Den\"\n.desc: You are in {.name}.\n"
	got, _, err := evalState(t, grife, "kitchen", `.desc`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "You are in The Den.")
}

func TestEvalTemplateViaObjectFieldUsesOwner(t *testing.T) {
	// Read of a template via `obj.field` binds the template's `.x` to the owner
	// object (`kitchen`), even though it is referenced from room's base.
	grife := "kitchen:\n.name: \"The Den\"\n.desc: You are in {.name}.\nroom:\n"
	got, _, err := evalState(t, grife, "room", `kitchen.desc`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "You are in The Den.")
}

// TestEvalTemplateSurfacesBlockPrint checks that a template whose snippet block
// prints a bare intermediate string surfaces that line as printed output (on top
// of the block's final returned value), instead of silently dropping it. This is
// what lets an `intro` field made of two strings show the title line as well as
// the returned help text.
func TestEvalTemplateSurfacesBlockPrint(t *testing.T) {
	grife := "kitchen:\n.title: XX\n.intro: {\n    \"<b>{.title}</b>\"\n    \"help\"\n}\n"
	text, prt, err := evalStatePrint(t, grife, "kitchen", `.intro`, true)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, text, "help")
	if len(prt) != 1 || prt[0] != "<b>XX</b>" {
		t.Fatalf("block print output = %v, want the intermediate bare string surfaced", prt)
	}
}

func TestEvalErrorCarriesOwnerPath(t *testing.T) {
	// A runtime error inside a snippet whose compiling produced a path is
	// labelled with that path, in addition to the source position.
	st := model.NewState()
	prog := parseProg(t, `undefined_thing + 1`)
	prog.Path = "kitchen.desc"
	_, _, _, err := Evaluate(st, nil, prog, true)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "kitchen.desc") {
		t.Fatalf("error %q does not carry the owner path", err.Error())
	}
}

func TestEvalObjectKeyword(t *testing.T) {
	// `object` allocates a fresh, empty world object under a generated ID
	// (base + next free N: object1, object2, ...) and returns a reference to it,
	// which can be populated by field/key write. Allocating is a state mutation,
	// so it happens in a function context, never a lazy snippet.
	grife := "kitchen:\n"
	got, _, err := evalState(t, grife, "", `d = object
set(d, "a", 1)
get(d, "a")`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "1")

	// Every evaluation allocates a distinct, non-colliding ID.
	ids, _, err := evalState(t, grife, "", `a = object
b = object
c = object
str(a) + " " + str(b) + " " + str(c)`, false)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, ids, "object1 object2 object3")

	// Creating an object from a lazy snippet is rejected (read-only context).
	if _, _, err := evalString(t, `d = object`); err == nil {
		t.Fatal("expected an error creating an object in a lazy snippet")
	}
}

func TestEvalNestedCallChainTrace(t *testing.T) {
	// A runtime error deep inside a nested call chain must carry the whole
	// owner path (`kitchen.desc -> myFn -> myFn2`), not just the deepest body's
	// declaration path.
	grife := "myFn2: x => missing_thing + 1\nmyFn: x => myFn2(x)\nkitchen:\n.desc: You are in {myFn(2)}.\n"
	_, _, err := evalState(t, grife, "room", `kitchen.desc`, true)
	if err == nil {
		t.Fatal("expected an error")
	}
	got := err.Error()
	for _, frag := range []string{"kitchen.desc", "myFn", "myFn2"} {
		if !strings.Contains(got, frag) {
			t.Fatalf("nested trace %q missing %q", got, frag)
		}
	}
	t.Logf("nested trace: %s", got)
}

func TestEvalTemplateErrorCarriesOwnerPath(t *testing.T) {
	// A template block that fails at runtime is labelled with the owning field
	// (kitchen.desc), which the parser fills into the block AST's Path.
	grife := "kitchen:\n.desc: You are in {missing_thing}.\n"
	_, _, err := evalState(t, grife, "room", `kitchen.desc`, true)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "kitchen.desc") {
		t.Fatalf("error %q does not carry the owner path", err.Error())
	}
}

// TestEvalMissingFieldReadsNone locks in the §3 contract: reading a field/key
// that does not exist on an object or dictionary returns `none`, not an error.
func TestEvalMissingFieldReadsNone(t *testing.T) {
	const game = "ship:\n.hold: 3\n"
	cases := []struct{ code, want string }{
		{"ship.missing == none", "true"},      // object field via select
		{"ship.missing", "none"},              // select reads none
		{"ship[\"missing\"] == none", "true"}, // object field via index
		{"ship.hold == none", "false"},        // present field is not none
	}
	for _, c := range cases {
		got, _, err := evalState(t, game, "", c.code, true)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.code, err)
			continue
		}
		expect(t, got, c.want)
	}
	// Reading a missing key of a fresh instance also yields none. clone(ship)
	// allocates an object (a state mutation), so it runs in a function context.
	got, _, err := evalState(t, game, "", `clone(ship)["missing"] == none`, false)
	if err != nil {
		t.Errorf("clone missing: %v", err)
	} else {
		expect(t, got, "true")
	}
}

// TestEvalReadFieldOfNone locks in the §3 contract extension: reading a field of
// the value `none` yields `none` (a chained optional path never errors), rather
// than a runtime error.
func TestEvalReadFieldOfNone(t *testing.T) {
	cases := []struct{ code, want string }{
		{"none.name", "none"},
		{"none.name == none", "true"},
		{"none.a.b.c", "none"}, // deep chain stays none
	}
	for _, c := range cases {
		got, _, err := evalState(t, "", "/dev/null", c.code, true)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.code, err)
			continue
		}
		expect(t, got, c.want)
	}
}

// TestEvalIncDec runs a state-eval harness over explicit `=>` bodies that
// mutate a base-object field with `++` / `--` and the compound assignments.
// It verifies both the returned value and the post-mutation field value.
func TestEvalIncDecAndCompound(t *testing.T) {
	const game = "*game:\n.turn: 0\n.counter: 5\n"

	p := parser.New()
	if err := p.AddFile("game.grife", []byte(game)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	base := st.Get("*game")

	// eval evaluates snippet against the shared state/base (mutable context).
	eval := func(snippet string) string {
		prog := parseProg(t, snippet)
		v, _, _, err := Evaluate(st, base, prog, false)
		if err != nil {
			t.Fatalf("eval %q: %v", snippet, err)
		}
		return fmtValue(v)
	}
	// expectErr checks that evaluating snippet yields an error.
	expectErr := func(snippet string) {
		prog := parseProg(t, snippet)
		if _, _, _, err := Evaluate(st, base, prog, false); err == nil {
			t.Errorf("eval %q: expected error, got none", snippet)
		}
	}

	// `++` / `--` produce no value but mutate the int field.
	expect(t, eval(`.turn`), "0")
	expect(t, eval(`.turn++`), "none")
	expect(t, eval(`.turn`), "1")
	expect(t, eval(`.turn--`), "none")
	expect(t, eval(`.turn`), "0")

	// Compound assignments return the new value.
	expect(t, eval(`.turn += 4`), "4")
	expect(t, eval(`.turn`), "4")
	expect(t, eval(`.turn -= 1`), "3")
	expect(t, eval(`.turn *= 3`), "9")
	expect(t, eval(`.turn /= 4`), "2")
	expect(t, eval(`.counter`), "5")
	expect(t, eval(`.counter += .turn`), "7")
	expect(t, eval(`.counter`), "7")

	// The operators work on locals too.
	expect(t, eval(`n = 10; n--; n`), "9")
	expect(t, eval(`n = 2; n *= 5; n += 1; n`), "11")

	// `++`/`--` require an int lvalue and a declared local.
	st.Get("*game").Fields["label"] = model.NewString("x")
	expectErr(`.label++ `)     // string field: not int
	expectErr(`.turn += "s" `) // mixed compound add
	expectErr(`undeclared++ `) // unknown local
}

// evalMethod rounds up a grife source into a State and evaluates the named
// field of `obj` as a method, so `super()` inside re-dispatches up the
// receiver's parent chain.
func evalMethod(t *testing.T, grife, obj, name string, args []*model.Value) (string, []string, error) {
	t.Helper()
	p := parser.New()
	if err := p.AddFile("game.grife", []byte(grife)); err != nil {
		t.Fatalf("AddFile: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	base := st.Get(obj)
	v, ok := st.Lookup(base, name)
	if !ok || v.Kind != model.KindFunction {
		t.Fatalf("object %q has no method %q", obj, name)
	}
	val, dbg, prt, _, _, err := EvaluateMethod(st, base, v.Fn.BodyAst, v.Fn.Params, args, false, name)
	if err != nil {
		return "", dbg, err
	}
	if val == nil || val.Kind == model.KindNone {
		return strings.Join(prt, "\n"), dbg, nil
	}
	return fmtValue(val), dbg, nil
}

// TestSuperDispatchesToParent locks in the `super()` mechanic: an override that
// calls super() re-runs the same method name on the nearest ancestor defining
// it, with the inheritor as the receiver so relative field reads resolve on it.
func TestSuperDispatchesToParent(t *testing.T) {
	const game = "*game:\n.greet: name => \"hi { name }!\"\ngame: *game\n.greet: name => super() + \" (extended)\"\n"
	got, _, err := evalMethod(t, game, "game", "greet", []*model.Value{model.NewString("world")})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "hi world! (extended)")
}

// TestSuperRunsOnReceiver checks that the parent body still resolves relative
// reads (`.turn`) against the inheritor, not against the ancestor where the
// body is declared.
func TestSuperRunsOnReceiver(t *testing.T) {
	const game = "*game:\n.turn: 1\n.step: () => .turn + 1\ngame: *game\n.turn: 10\n.step: () => super() + 1\n"
	got, _, err := evalMethod(t, game, "game", "step", nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "12") // parent reads .turn on the inheritor (10) + 1, then + 1
}

// TestSuperShadowDispatchesToOverriddenOriginal pins the `!obj.field:` override
// shadow: super() in the overriding body re-dispatches to the object's previous
// directly-declared value (captured at the `!`), not to the ancestor.
func TestSuperShadowDispatchesToOverriddenOriginal(t *testing.T) {
	const game = "*verb:\n.do: what => \"fallback:\" + what\ntake: *verb\n.do: what => \"orig:\" + what\n!take.do: what => \"new:\" + super()\n"
	got, _, err := evalMethod(t, game, "take", "do", []*model.Value{model.NewString("x")})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "new:orig:x")
}

// TestSuperShadowFallsThroughToAncestor: overriding a field the object never
// directly declared captures no shadow, so super() falls through to the nearest
// ancestor that defines it (the pre-override behaviour).
func TestSuperShadowFallsThroughToAncestor(t *testing.T) {
	const game = "*verb:\n.do: what => \"fallback:\" + what\nwalk: *verb\n!walk.do: what => \"new:\" + super()\n"
	got, _, err := evalMethod(t, game, "walk", "do", []*model.Value{model.NewString("x")})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "new:fallback:x")
}

// TestSuperForwardsOriginalArgs checks that a bare super() forwards the method's
// original arguments to the ancestor; explicit arguments at the call site win.
const superGame = "*game:\n.fmt: a, b => \"{ a }|{ b }\"\ngame: *game\n.fmt: a, b => \"[\" + super(b, a) + \"]\"\n"

func TestSuperForwardsOriginalArgs(t *testing.T) {
	// Bare super(): original args forwarded.
	game2 := "*game:\n.fmt: a, b => \"{ a }|{ b }\"\ngame: *game\n.fmt: a, b => \"[\" + super() + \"]\"\n"
	got, _, err := evalMethod(t, game2, "game", "fmt", []*model.Value{model.NewString("1"), model.NewString("2")})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "[1|2]")
}

func TestSuperExplicitArgsWin(t *testing.T) {
	// Explicit arguments override the forwarded ones.
	got, _, err := evalMethod(t, superGame, "game", "fmt", []*model.Value{model.NewString("1"), model.NewString("2")})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, "[2|1]")
}

func TestSuperOutsideMethodErrors(t *testing.T) {
	// A bare call to super() outside any method context is a runtime error.
	_, _, err := evalString(t, `super()`)
	if err == nil {
		t.Fatal("expected an error for super() outside a method")
	}
	if !strings.Contains(err.Error(), "super") {
		t.Fatalf("error %q does not mention super", err.Error())
	}
}

func TestSuperNoAncestorErrors(t *testing.T) {
	// An override whose parent chain has no definition of the method errors.
	const game = "*game:\ngame: *game\n.greet: () => super()\n"
	_, _, err := evalMethod(t, game, "game", "greet", nil)
	if err == nil {
		t.Fatal("expected an error when no ancestor defines the method")
	}
	if !strings.Contains(err.Error(), "super") {
		t.Fatalf("error %q does not mention super", err.Error())
	}
}

// TestEvalExitBuiltin checks that the `exit` builtin requests game end, surfaced
// through EvaluateRun (not Evaluate, whose signature has no exit slot), and
// yields no value.
func TestEvalExitBuiltin(t *testing.T) {
	prog := parseProg(t, `"done"; builtin.exit() `)
	v, _, prt, exit, _, err := EvaluateRun(model.NewState(), nil, prog, "", nil, true)
	if err != nil {
		t.Fatalf("EvaluateRun: %v", err)
	}
	if !exit {
		t.Fatal("expected exit=true after builtin.exit()")
	}
	if v != nil && v.Kind != model.KindNone {
		t.Fatalf("exit() should yield no value, got %v", fmtValue(v))
	}
	// The statement before exit() still ran (its printed string is buffered).
	if len(prt) != 1 || prt[0] != "done" {
		t.Fatalf("prt = %v, want the pre-exit statement's output", prt)
	}

	// Without calling exit, EvaluateRun reports exit=false.
	prog2 := parseProg(t, `1 + 1 `)
	_, _, _, exit2, _, err := EvaluateRun(model.NewState(), nil, prog2, "", nil, true)
	if err != nil {
		t.Fatalf("EvaluateRun: %v", err)
	}
	if exit2 {
		t.Fatal("a normal program must not request exit")
	}
}

// TestEvalErrorBuiltin checks that the `error` builtin signals a runtime/logic
// error to the evaluator: the run returns a non-nil error carrying the message,
// the statements around the call still execute, and when error() is called
// several times in one run the FIRST call's message wins.
func TestEvalErrorBuiltin(t *testing.T) {
	prog := parseProg(t, `"start"; error("field X is missing") `)
	v, _, prt, _, _, err := EvaluateRun(model.NewState(), nil, prog, "", nil, true)
	if err == nil {
		t.Fatal("expected a non-nil error after error()")
	}
	if !strings.Contains(err.Error(), "field X is missing") {
		t.Fatalf("error %q does not carry the error() message", err.Error())
	}
	if v != nil {
		t.Fatalf("error() run should yield no value, got %v", fmtValue(v))
	}
	// The statement before error() still ran (its printed string is buffered).
	if len(prt) != 1 || prt[0] != "start" {
		t.Fatalf("prt = %v, want the pre-error statement's output", prt)
	}

	// When error() is called several times in one run, the FIRST call's message
	// is the one returned.
	multi := parseProg(t, `error("first problem"); error("second problem") `)
	_, _, _, _, _, err2 := EvaluateRun(model.NewState(), nil, multi, "", nil, true)
	if err2 == nil {
		t.Fatal("expected a non-nil error for multiple error() calls")
	}
	if !strings.Contains(err2.Error(), "first problem") {
		t.Fatalf("error %q should carry the first error() message", err2.Error())
	}
	if strings.Contains(err2.Error(), "second problem") {
		t.Fatalf("error %q must not carry the later error() message", err2.Error())
	}

	// Without calling error, no logic error is reported.
	ok := parseProg(t, `1 + 1 `)
	_, _, _, _, _, err3 := EvaluateRun(model.NewState(), nil, ok, "", nil, true)
	if err3 != nil {
		t.Fatalf("a normal program must not produce an error, got %v", err3)
	}
}

// TestRefRendersIdentifier checks that stringifying a state-object reference
// (via string interpolation, and equally via the str() builtin / ToString)
// renders the object's identifier, so `"{kitchen}"` reads `kitchen`.
func TestRefRendersIdentifier(t *testing.T) {
	p := parser.New()
	p.AddFile("game.grife", []byte("room:\nkitchen: room\n"))
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	prog := parseProg(t, `"kitchen id is {kitchen}" `)
	v, _, _, _, _, err := EvaluateRun(st, nil, prog, "", nil, false)
	if err != nil {
		t.Fatalf("EvaluateRun: %v", err)
	}
	if v.Str != "kitchen id is kitchen" {
		t.Fatalf("interpolation = %q, want %q", v.Str, "kitchen id is kitchen")
	}
}
