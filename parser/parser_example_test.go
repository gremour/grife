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
	// kitchen (parents: room)
	//   .desc: template
	//     "A cosy room. There are {.knives + .forks} utensils here."
	//   .forks: 10
	//   .knives: 3
	//
	// room (parents: none)
	//   .desc: "Default desc"
	//   .level: 3
	//   .name: "Default room"
}

// Example_error1 verifies that a self-inheriting object is rejected.
func Example_error1() {
	data, err := os.ReadFile("../examples/error1.grife")
	if err != nil {
		fmt.Println("read error:", err)
		return
	}
	p := New()
	if err := p.AddFile("error1.grife", data); err != nil {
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
	data, err := os.ReadFile("../examples/error2.grife")
	if err != nil {
		fmt.Println("read error:", err)
		return
	}
	p := New()
	if err := p.AddFile("error2.grife", data); err != nil {
		fmt.Println(err)
	}

	// Output:
	// error: unterminated string literal
	//   --> error2.grife:2:8
	// 2 | .name: "Default room
	//   |        ^^^^^^^^^^^^^
}

// Example_features parses the features tour and prints the resulting state.
func Example_features() {
	data, err := os.ReadFile("../examples/features.grife")
	if err != nil {
		fmt.Println("read error:", err)
		return
	}
	p := New()
	if err := p.AddFile("features.grife", data); err != nil {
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
	// attic (parents: room)
	//   .n: @room
	//
	// book (parents: item)
	//   (no fields)
	//
	// box (parents: item, container)
	//   .movable: false
	//
	// container (parents: none)
	//   .takeable: false
	//
	// go (parents: verb)
	//   .action: direction => {
	//     "You go { direction }."
	// }
	//   .names: ["n", "north", "с", "север", "go"]
	//
	// item (parents: none)
	//   .movable: true
	//
	// kitchen (parents: room)
	//   .announce: template
	//     "{\"Stock values: { .knives } knives, { .forks } forks.\"}"
	//   .arithmetic: template
	//     "{2 + 3 * 4}"
	//   .asFloat: template
	//     "{float(2)}"
	//   .asText: template
	//     "{str(5)}"
	//   .average: template
	//     "{sum: 0\n    count: 0\n    for p in .prices {\n        sum = sum + p\n        count = count + 1\n    }\n    if count == 0 { 0 } else { sum / count }}"
	//   .braces: "Use { these } literally."
	//   .bright: template
	//     "{.tags + [\"bright\"]}"
	//   .byIndex: template
	//     "{kitchen.stock[\"forks\"]}"
	//   .byName: template
	//     "{get(kitchen.stock, \"forks\")}"
	//   .compute: template
	//     "{a: 1\n    b: 2\n    a + b}"
	//   .copyTags: template
	//     "{.tags.append(\"warm\")}"
	//   .count: 13
	//   .countdown: template
	//     "{i: 3\n    out: \"\"\n    for i > 0 {\n        out = out + str(i)\n        i = i - 1\n    }\n    out                         # \"321\"}"
	//   .deepSame: template
	//     "{deepEquals([1, 2], [1, 2])}"
	//   .description: "It has many utensils."
	//   .firstTag: template
	//     "{.tags[0]}"
	//   .floatDiv: template
	//     "{float(7) / float(2)}"
	//   .floatString: "3.14"
	//   .forks: 10
	//   .hasKit: template
	//     "{.name.contains(\"Kit\")}"
	//   .hasKnife: template
	//     "{contains(kitchen.stock, \"knives\")}"
	//   .intDiv: template
	//     "{7 / 2}"
	//   .joined: template
	//     "{[\"a\", \"b\"].join(\"|\")}"
	//   .knives: 3
	//   .lastMark: 0
	//   .levelType: template
	//     "{typeOf(.level)}"
	//   .mood: template
	//     "{.knives + .forks > 5 ? \"crowded\" : \"quiet\"}"
	//   .name: "Kitchen"
	//   .note: template
	//     "{debug(\"evaluating kitchen.note\")\n    \"noted\"}"
	//   .optional: none
	//   .para: "Line one.\n                    Line two of the same paragraph.\n\n                    A new paragraph."
	//   .prices: [2, 4, 6, 8]
	//   .ratio: 0.5
	//   .realLen: template
	//     "{builtin.len(\"abc\")}"
	//   .rem: template
	//     "{7 % 2}"
	//   .report: template
	//     "There are {.knives + .forks} utensils."
	//   .shadowDemo: template
	//     "{len: \"abc\"\n    builtin.len(len)         # escape: the real built-in reads the local string -> 3}"
	//   .snapshot: template
	//     "{clone(room)}"
	//   .some: template
	//     "{describe(.knives)}"
	//   .startsWithK: template
	//     "{.name.startsWith(\"K\")}"
	//   .stock: {forks: 2, knives: 5}
	//   .stockKeys: template
	//     "{keys(kitchen.stock)}"
	//   .stockTotal: template
	//     "{sum: 0\n    for k in kitchen.stock {\n        sum = sum + kitchen.stock[k]\n    }\n    sum}"
	//   .tagCount: template
	//     "{len(.tags)}"
	//   .tagList: template
	//     "{.tags}"
	//   .tags: ["quiet", "dark"]
	//   .tagsIsArr: template
	//     "{isArray(.tags)}"
	//   .tagsType: template
	//     "{typeOf(.tags)}"
	//   .truncated: template
	//     "{int(3.14)}"
	//   .uptoThree: template
	//     "{s: \"\"\n    for x in 10 {\n        if x == 3 { break }     # stop at 3\n        s = s + str(x)\n    }\n    s                           # \"012\"}"
	//   .verbsInGame: template
	//     "{findByAncestor(verb)}"
	//   .verdict: template
	//     "{if .knives > 0 and .forks > 0 {\n        \"stocked\"\n    } else {\n        \"empty\"\n    }}"
	//   .verdictShort: template
	//     "{.knives > 0 and .forks > 0 ? \"stocked\" : \"empty\"}"
	//   .visited: false
	//   .words: template
	//     "{\"a b c\".split(\" \")}"
	//
	// look (parents: verb)
	//   .action: target => {
	//     if target != none {
	//         target.desc
	//     } else {
	//         "You look around."
	//     }
	// }
	//   .names: ["look", "осмотреться"]
	//
	// player (parents: room)
	//   .inventory: {}
	//
	// room (parents: none)
	//   .desc: "A bare room."
	//   .level: 3
	//   .name: "Room"
	//
	// shelf (parents: item)
	//   .holds: [@book]
	//
	// silverKey (parents: item)
	//   .adj: "серебрянный"
	//   .adj_rod: "серебрянного"
	//   .full_rod: "render_name(silverKey, silverKey.name_format, \"rod\")"
	//   .name: "ключ"
	//   .name_dat: "ключу"
	//   .name_format: "adj name"
	//   .name_pr: "ключе"
	//   .name_rod: "ключа"
	//   .name_tv: "ключом"
	//   .name_vin: "ключ"
	//
	// verb (parents: none)
	//   .action: cmd => "unimplemented"
	//   .names: []
	//
	// function describe: count => {
	//     if count == 1 {
	//         return "one item"
	//     }
	//     str(count) + " items"
	// }
	//
	// function mark: () => {
	//     .lastMark = .knives + .forks
	// }
	//
	// function nav: () => {
	//
	//     if player.location != none and player.location.n != none {
	//         player.location = player.location.n
	//     }
	//     "moved"
	// }
	//
	// function sum2: a, b => a + b
	//
	// function take: thing => {
	//     if contains(kitchen.stock, thing) {
	//         set(kitchen.stock, thing, false)
	//         set(player.inventory, thing, true)
	//         "You take the " + thing + "."
	//     } else {
	//         "There is no " + thing + " here."
	//     }
	// }
}
