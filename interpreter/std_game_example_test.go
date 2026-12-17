package interpreter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
)

// TestInterpolatedStringEvaluation checks that code-layer interpolation renders
// locals, bare `.`-snippets and method-call values, and that alternate `'`
// quotes resolve nested string delimiters.
func TestInterpolatedStringEvaluation(t *testing.T) {
	cases := []struct{ src, want string }{
		{`"Hello {name}!"`, "Hello World!"},
		{`"a{1+2}b"`, "a3b"},
		{`"x={arr.join(', ')}"`, "x=1, 2, 3"},
	}
	for _, tc := range cases {
		prog, err := parser.ParseProgram(`name = "World"`+"\n"+`arr = [1, 2, 3]`+"\n"+tc.src, model.Pos{File: "t", Line: 1, Col: 1})
		if err != nil {
			t.Fatalf("ParseProgram: %v", err)
		}
		st := model.NewState()
		v, _, _, err := Evaluate(st, nil, prog, false)
		if err != nil {
			t.Fatalf("Evaluate(%q): %v", tc.src, err)
		}
		if v.Str != tc.want {
			t.Fatalf("Evaluate(%q) = %q, want %q", tc.src, v.Str, tc.want)
		}
	}
}

// evalDriver parses src (a snippet body without outer braces) and evaluates it
// mutably against st, returning the resulting value.
func evalDriver(st *model.State, src string) (*model.Value, error) {
	prog, err := parser.ParseProgram(src, model.Pos{File: "<driver>", Line: 1, Col: 1})
	if err != nil {
		return nil, err
	}
	v, _, _, err := Evaluate(st, nil, prog, false)
	return v, err
}

// Example_game reads the standard library and a game file, then plays a short
// move: the player is placed in the kitchen and steps east into the cellar. The
// example exercises reading and executing real `.grife` sources end to end.
func Example_game() {
	// The stdlib lives as several `.grife` files under stdlib/stdru; load them
	// all, like grifec does when handed a directory.
	stdlibEntries, err := os.ReadDir("../stdlib/stdru")
	if err != nil {
		fmt.Println("read stdlib dir error:", err)
		return
	}
	game, err := os.ReadFile("../examples/testgame.grife")
	if err != nil {
		fmt.Println("read game error:", err)
		return
	}
	p := parser.New()
	for _, e := range stdlibEntries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".grife") {
			continue
		}
		data, err := os.ReadFile(filepath.Join("../stdlib/stdru", e.Name()))
		if err != nil {
			fmt.Println("read stdlib error:", err)
			return
		}
		if err := p.AddFile(e.Name(), data); err != nil {
			fmt.Println("parse stdlib error:", err)
			return
		}
	}
	if err := p.AddFile("testgame.grife", game); err != nil {
		fmt.Println("parse game error:", err)
		return
	}
	st, err := p.Finalize()
	if err != nil {
		fmt.Println("finalize error:", err)
		return
	}

	// Place the player in the starting room.
	if _, err := evalDriver(st, "move_player(kitchen)"); err != nil {
		fmt.Println("move error:", err)
		return
	}

	// Step east (kitchen.e -> cellar) and describe the new room.
	desc, err := evalDriver(st, "go.do(east)")
	if err != nil {
		fmt.Println("go error:", err)
		return
	}

	// Where is the player now?
	loc, err := evalDriver(st, "player.location")
	if err != nil {
		fmt.Println("read location error:", err)
		return
	}
	fmt.Printf("location: %s\n", loc.Ref)
	fmt.Printf("go.do(east) ->\n%s\n", desc.Str)

	// Output:
	// location: cellar
	// go.do(east) ->
	// <b>Погреб кухни</b>
	// Здесь сыро и прохладно.
	// Здесь пусто
	// <i>Выходы: запад</i>
}
