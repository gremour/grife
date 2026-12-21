package parser

import (
	"fmt"
	"os"
)

// Example_basic parses the basic example and prints the resulting state.
func Example_basic() {
	data, err := os.ReadFile("../examples/basic.grife")
	if err != nil {
		fmt.Println("read error:", err)
		return
	}
	p := New()
	if err := p.AddFile("basic.grife", data); err != nil {
		fmt.Println("parse error:", err)
		return
	}
	state, err := p.Finalize()
	if err != nil {
		fmt.Println("finalize error:", err)
		return
	}
	fmt.Print(state.String())

	// Output:
	// kitchen: @room
	//   .desc: <template>
	//     "A cosy room. There are {.knives + .forks} utensils here."
	//   .forks: 10
	//   .knives: 3
	//
	// room:
	//   .desc: "Default desc"
	//   .level: 3
	//   .name: "Default room"
}

