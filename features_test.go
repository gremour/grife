// Package grife_test hosts cross-package feature examples that used to live
// scattered across the parser and interpreter packages and read helper sources
// from examples/. Their sources are inlined here as literals so the visitors'
// examples/ folder holds only presentable, intended examples. New happy- and
// failure-path feature tests for the parser and interpreter belong here too.
package grife_test

import (
	"fmt"

	"github.com/gremour/grife/interpreter"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
)

// Contents of the feature sources that previously lived under examples/. They
// are kept as literals (instead of files) so these tests exercise the exact
// sources without shipping them as visitor-facing examples.
const (
	error1Src = `room: room
.name: Default room
# Error: self-inheritance`

	error2Src = `room:
.name: "Default room
# Error: unterminated string (it CAN be multiline, but there's no matching " in file at all)`

	intrpfuncSrc = `foo: => { "Here's interpolated string literal: { "hello" }" }`

	quotemixSrc = `room:
.desc: "Verifying 'quoted' text"`
)

// evalDriver parses src (a snippet body without outer braces) and evaluates it
// mutably against st, returning the resulting value.
func evalDriver(st *model.State, src string) (*model.Value, error) {
	prog, err := parser.ParseProgram(src, model.Pos{File: "<driver>", Line: 1, Col: 1})
	if err != nil {
		return nil, err
	}
	v, _, _, err := interpreter.Evaluate(st, nil, prog, false)
	return v, err
}

// Example_error1 verifies that a self-inheriting object is rejected.
func Example_error1() {
	p := parser.New()
	if err := p.AddFile("error1.grife", []byte(error1Src)); err != nil {
		fmt.Println(err)
		return
	}
	if _, err := p.Finalize(); err != nil {
		fmt.Println(err)
	}

	// Output:
	// error: inheritance cycle detected at object "room"
	//   --> error1.grife:1:1
	// 1 | room: room
	//   | ^^^^^^^^^^
}

// Example_error2 verifies that an unterminated string literal is rejected.
func Example_error2() {
	p := parser.New()
	if err := p.AddFile("error2.grife", []byte(error2Src)); err != nil {
		fmt.Println(err)
	}

	// Output:
	// error: unterminated string literal
	//   --> error2.grife:2:8
	// 2 | .name: "Default room
	//   |        ^^^^^^^^^^^^^
}

// Example_interpFunc calls a single `=>` function whose body is an interpolated
// string literal whose `{ "hello" }` part splices the string `hello`. The inner
// interpolation string uses the *same* `"` delimiter as the enclosing literal —
// block matching must skip nested quoted strings regardless of which quote
// character they use.
func Example_interpFunc() {
	p := parser.New()
	if err := p.AddFile("intrpfunc.grife", []byte(intrpfuncSrc)); err != nil {
		fmt.Println("parse error:", err)
		return
	}
	st, err := p.Finalize()
	if err != nil {
		fmt.Println("finalize error:", err)
		return
	}
	v, err := evalDriver(st, "foo()")
	if err != nil {
		fmt.Println("call error:", err)
		return
	}
	fmt.Println(v.Str)

	// Output:
	// Here's interpolated string literal: hello
}

// Example_quoteMix loads a data-layer field whose value is a double-quoted
// string containing single quotes: `"Verifying 'quoted' text"`. In an
// interchange-quote language it must parse as an ordinary string — the inner
// `'` characters are literal text and must not be mistaken for delimiters.
func Example_quoteMix() {
	p := parser.New()
	if err := p.AddFile("quotemix.grife", []byte(quotemixSrc)); err != nil {
		fmt.Println("parse error:", err)
		return
	}
	st, err := p.Finalize()
	if err != nil {
		fmt.Println("finalize error:", err)
		return
	}
	obj := st.Get("room")
	if obj == nil {
		fmt.Println("room not found")
		return
	}
	v, ok := st.Lookup(obj, "desc")
	if !ok {
		fmt.Println("desc not found")
		return
	}
	fmt.Println(v.Str)

	// Output:
	// Verifying 'quoted' text
}
