package interpreter

import (
	"strings"
	"testing"

	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
)

// TestIndexReadErrorCarriesPosition locks in that a runtime index error from a
// direct object read (`obj[<non-string key>]`) is wrapped with the index
// expression's source position, so it renders Rust-style (arrow + caret)
// instead of as a bare message. Regression for `get_in`: it previously printed
// `get_in.do -> object lookup key must be a string` with no `-->`/`^^^` block.
func TestIndexReadErrorCarriesPosition(t *testing.T) {
	const game = "box:\nerr_verb:\n.f: where => where[1]\n"
	p := parser.New()
	if err := p.AddFile("game.grife", []byte(game)); err != nil {
		t.Fatal(err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatal(err)
	}
	base := st.Get("err_verb")
	v, ok := st.Lookup(base, "f")
	if !ok || v.Kind != model.KindFunction {
		t.Fatal("object err_verb has no method f")
	}
	_, _, _, _, _, err = EvaluateMethod(st, base, v.Fn.BodyAst, v.Fn.Params,
		[]*model.Value{model.NewRef("box")}, false, "f")
	if err == nil {
		t.Fatal("expected a runtime error")
	}
	out := model.RenderError(err, st)
	for _, frag := range []string{"err_verb.f:", "object lookup key must be a string", "--> game.grife:", "^^^"} {
		if !strings.Contains(out, frag) {
			t.Errorf("rendered error missing %q\n--- got ---\n%s", frag, out)
		}
	}
}