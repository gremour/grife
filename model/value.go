// Package model holds the in-memory representation of a grife state.
//
// This package is the shared foundation the other components (parser,
// interpreter, executor, serializer) operate on. It intentionally has no logic
// for parsing or executing code; it only describes the structures that make up
// a game state.
package model

import (
	"fmt"
	"strings"
)

// Kind distinguishes the concrete types a Value may hold. The language is
// statically typed (a field's type is fixed at declaration), so a Value knows
// its kind and carries exactly one payload.
type Kind uint8

const (
	// KindNone is the special value `none`, assignable to any field.
	KindNone Kind = iota
	// KindInt is an integer (Go int64). Literal `4`.
	KindInt
	// KindFloat is a floating point number (Go float64). Literal `4.0`.
	KindFloat
	// KindBool is a boolean. Literals `true` / `false`.
	KindBool
	// KindString is a string. Quoted literal, or an unquoted declarative value.
	KindString
	// KindRef is a reference to another object, written `@name`. Only meaningful
	// in the declarative data layer.
	KindRef
	// KindArray is an array of Values (homogeneous element type).
	KindArray
	// KindDict is a nested dictionary (an anonymous object literal).
	KindDict
	// KindTemplate is a string value that interleaves literal text and one or
	// more `{ ... }` code blocks. It is stored until the interpreter is built.
	//
	// Note: at this stage the embedded snippets are kept as raw text (see
	// KindSnippet). Once the interpreter exists, a Template is folded into a
	// single evaluable value; for now we record the source faithfully.
	KindTemplate
	// KindFunction is an explicit `=>` function value: a lazy value parsed at
	// load time and evaluated when called. At this stage its raw source is kept;
	// interpretation is a later step.
	KindFunction
)

// Snippet is a raw `{ ... }` code block as read from the source. It keeps both
// its raw text (used for faithful state rendering and source-level debug info)
// and, once parsed by the code-layer parser, the ready-to-walk AST it compiles
// to. Parse and evaluation of the body are a later step (see Ast).
type Snippet struct {
	Text string // the block's text, without the surrounding `{ }`.
	File string // the source file the block came from.
	Line int    // 1-based line of the block's opening `{`.
	Col  int    // 1-based column of the block's opening `{`.

	// Ast is the parsed body, filled in by the code-layer parse pass. It may be
	// nil while only the raw text is available (e.g. before that pass runs or in
	// a state that dropped non-essential parse output).
	Ast *Program
}

// Part is one element of a KindTemplate value: either a run of literal text or
// a code block. Exactly one of Text / Block is meaningful.
type Part struct {
	Text  string
	Block *Snippet // nil when this part is literal text.
}

// Function is an explicit `=>` function value. It keeps its raw source (the
// argument list and body text, plus where it came from) for faithful state
// rendering, and the parsed body AST once the code-layer parse pass runs.
// Parsing and evaluation of the body are a later step (see BodyAst).
type Function struct {
	Params string // the argument list text before `=>`.
	Body   string // the body text after `=>`.
	File   string // the source file the function was declared in.
	Line   int    // 1-based line of the declaration.
	Col    int    // 1-based column of the declaration.

	// BodyAst is the parsed function body, filled in by the code-layer pass.
	// It may be nil while only the raw body text is available.
	BodyAst *Program
}

// Value is a single field value of a statically-inferred type.
type Value struct {
	Kind Kind

	Int   int64
	Float float64
	Bool  bool
	Str   string
	Ref   string // KindRef: ID of the referenced object.
	Array []*Value
	// ElemKind, meaningful only for KindArray, is the array's homogeneous element
	// type: inferred from the first non-none element and fixed from then on.
	// An empty array (`[]`) keeps ElemKind KindNone until a typed element is added.
	ElemKind Kind
	Dict     map[string]*Value
	Parts    []Part // KindTemplate: ordered literal-text / code-block parts.
	Fn       Function
	// Base, meaningful only for KindTemplate, is the object in whose field the
	// template is declared. A template's bare `.` resolves against it. It is
	// filled by the parser when a template is attached to an object field and
	// survives `clone`, so a template read out of a cloned dict still knows its
	// owner (architecture §5).
	Base *Object
}

// NewInt / NewFloat / NewBool / NewString / NewRef are small constructors that
// set the kind and its payload at once.
func NewInt(v int64) *Value     { return &Value{Kind: KindInt, Int: v} }
func NewFloat(v float64) *Value { return &Value{Kind: KindFloat, Float: v} }
func NewBool(v bool) *Value     { return &Value{Kind: KindBool, Bool: v} }
func NewString(v string) *Value { return &Value{Kind: KindString, Str: v} }
func NewRef(target string) *Value {
	return &Value{Kind: KindRef, Ref: target}
}

// NewArray builds an array value from its elements. elemKind is the array's
// homogeneous element type (KindNone for an empty/`[]` array).
func NewArray(elems []*Value, elemKind Kind) *Value {
	if elems == nil {
		elems = []*Value{}
	}
	return &Value{Kind: KindArray, Array: elems, ElemKind: elemKind}
}

// NewFunction builds a function value from its raw argument list and body.
func NewFunction(params, body, file string, line, col int) *Value {
	return &Value{Kind: KindFunction, Fn: Function{Params: params, Body: body, File: file, Line: line, Col: col}}
}

// NewValueNone returns the special `none` value.
func NewValueNone() *Value { return &Value{Kind: KindNone} }

// TemplateString builds the textual source form of a KindTemplate value: it
// reassembles the literal parts and their `{ ... }` blocks so the result reads
// exactly like the original field declaration.
func (v *Value) TemplateString() string {
	var sb strings.Builder
	for _, p := range v.Parts {
		if p.Block != nil {
			sb.WriteString("{")
			sb.WriteString(p.Block.Text)
			sb.WriteString("}")
		} else {
			sb.WriteString(p.Text)
		}
	}
	return sb.String()
}

// TypeName returns a short human name for the value's kind, used in the state
// presentation for scalar values.
func (k Kind) String() string {
	switch k {
	case KindNone:
		return "none"
	case KindInt:
		return "int"
	case KindFloat:
		return "float"
	case KindBool:
		return "bool"
	case KindString:
		return "string"
	case KindRef:
		return "ref"
	case KindArray:
		return "array"
	case KindDict:
		return "dict"
	case KindTemplate:
		return "template"
	case KindFunction:
		return "function"
	default:
		return fmt.Sprintf("kind(%d)", k)
	}
}
