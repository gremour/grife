package interpreter

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gremour/grife/model"
)

// toString renders a value as grife's string form — used by the `str()` builtin
// and by template-string interpolation.
func (rt *runtime) toString(v *model.Value) (string, error) {
	switch v.Kind {
	case model.KindNone:
		return "none", nil
	case model.KindInt:
		return fmt.Sprintf("%d", v.Int), nil
	case model.KindFloat:
		return fmt.Sprintf("%g", v.Float), nil
	case model.KindBool:
		if v.Bool {
			return "true", nil
		}
		return "false", nil
	case model.KindString:
		return v.Str, nil
	case model.KindRef:
		return v.Ref, nil
	case model.KindArray:
		var sb strings.Builder
		sb.WriteString("[")
		for i, e := range v.Array {
			if i > 0 {
				sb.WriteString(", ")
			}
			s, err := rt.toString(e)
			if err != nil {
				return "", err
			}
			sb.WriteString(s)
		}
		sb.WriteString("]")
		return sb.String(), nil
	case model.KindDict:
		var sb strings.Builder
		sb.WriteString("{")
		keys := make([]string, 0, len(v.Dict))
		for k := range v.Dict {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i > 0 {
				sb.WriteString(", ")
			}
			s, err := rt.toString(v.Dict[k])
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&sb, "%s: %s", k, s)
		}
		sb.WriteString("}")
		return sb.String(), nil
	case model.KindTemplate:
		return v.TemplateString(), nil
	case model.KindFunction:
		return v.Fn.Params + " => " + v.Fn.Body, nil
	default:
		return "", &rtError{msg: "cannot render a value of kind " + v.Kind.String()}
	}
}
