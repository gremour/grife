package interpreter

import (
	"strings"

	"github.com/gremour/grife/model"
)

// renderTemplate folds a KindTemplate value into a single ready-to-return
// string: literal text parts are copied verbatim, and each `{ ... }` block part
// is evaluated against the current base object (lazily, read-only) with its
// result rendered and spliced in at the block's position.
//
// A snippet whose result is itself a string containing `{ }` is rendered as-is
// (the braces are literal text); templates are not recursively re-interpreted —
// every interpolation already exists in the original .grife source.
func (rt *runtime) renderTemplate(v *model.Value, base *model.Object) (*model.Value, error) {
	if base == nil {
		base = v.Base
	}
	var sb strings.Builder
	for _, part := range v.Parts {
		if part.Block == nil {
			sb.WriteString(part.Text)
			continue
		}
		if part.Block.Ast == nil {
			return nil, &rtError{msg: "template snippet not parsed"}
		}
		res, dbg, prt, err := Evaluate(rt.st, base, part.Block.Ast, true)
		rt.dbg = append(rt.dbg, dbg...)
		rt.prt = append(rt.prt, prt...)
		if err != nil {
			return nil, err
		}
		s, err := rt.toString(res)
		if err != nil {
			return nil, err
		}
		sb.WriteString(s)
	}
	return model.NewString(sb.String()), nil
}

// resolveTemplate renders the value if it is a KindTemplate (a field whose value
// is an interpolated string); any other kind is returned unchanged. base is the
// object that owns the field, against which the template's `.field` references
// resolve. It is called whenever a field value is read, so a template never
// leaks to the executor as parts — it always arrives as a finished string.
func (rt *runtime) resolveTemplate(v *model.Value, base *model.Object) (*model.Value, error) {
	if v.Kind == model.KindTemplate {
		return rt.renderTemplate(v, base)
	}
	return v, nil
}
