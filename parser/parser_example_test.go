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
	// attic: @room
	//   .n: @room
	//
	// book: @item
	//
	// box: @item, @container
	//   .movable: false
	//
	// container:
	//   .takeable: false
	//
	// go: @verb
	//   .action: direction => {
	//     "You go { direction }."
	// }
	//   .names: ["n", "north", "с", "север", "go"]
	//
	// item:
	//   .movable: true
	//
	// kitchen: @room
	//   .announce: <template>
	//     "{\"Stock values: { .knives } knives, { .forks } forks.\"}"
	//   .anyFirst: <template>
	//     "{want_array(.prices)[0]}"
	//   .arithmetic: <template>
	//     "{2 + 3 * 4}"
	//   .arrKept: <template>
	//     "{want_array(.prices)}"
	//   .arrLen: <template>
	//     "{len(want_array(.prices))}"
	//   .asFloat: <template>
	//     "{float(2)}"
	//   .asText: <template>
	//     "{str(5)}"
	//   .average: <template>
	//     "{sum: 0\n    count: 0\n    for p in .prices {\n        sum = sum + p\n        count = count + 1\n    }\n    if count == 0 { 0 } else { sum / count }}"
	//   .braces: "Use { these } literally."
	//   .bright: <template>
	//     "{.tags + [\"bright\"]}"
	//   .byIndex: <template>
	//     "{kitchen.stock[\"forks\"]}"
	//   .byName: <template>
	//     "{get(kitchen.stock, \"forks\")}"
	//   .compute: <template>
	//     "{a: 1\n    b: 2\n    a + b}"
	//   .copyTags: <template>
	//     "{.tags.append(\"warm\")}"
	//   .count: 13
	//   .countArray: <template>
	//     "{countOr(.prices)}"
	//   .countScalar: <template>
	//     "{countOr(7)}"
	//   .countdown: <template>
	//     "{i: 3\n    out: \"\"\n    for i > 0 {\n        out = out + str(i)\n        i = i - 1\n    }\n    out                         # \"321\"}"
	//   .deepSame: <template>
	//     "{deep_equals([1, 2], [1, 2])}"
	//   .depositTotal: <template>
	//     "{s: 0\n    for d in want_array(.deposit) {\n        s = s + d\n    }\n    s}                                                    # 0"
	//   .description: "It has many utensils."
	//   .firstTag: <template>
	//     "{.tags[0]}"
	//   .floatDiv: <template>
	//     "{float(7) / float(2)}"
	//   .floatString: "3.14"
	//   .forks: 10
	//   .hasKit: <template>
	//     "{.name.contains(\"Kit\")}"
	//   .hasKnife: <template>
	//     "{contains(kitchen.stock, \"knives\")}"
	//   .intDiv: <template>
	//     "{7 / 2}"
	//   .joined: <template>
	//     "{[\"a\", \"b\"].join(\"|\")}"
	//   .knives: 3
	//   .lastMark: 0
	//   .levelType: <template>
	//     "{type_of(.level)}"
	//   .mood: <template>
	//     "{.knives + .forks > 5 ? \"crowded\" : \"quiet\"}"
	//   .name: "Kitchen"
	//   .note: <template>
	//     "{debug(\"evaluating kitchen.note\")\n    \"noted\"}"
	//   .optional: none
	//   .para: "Line one. Line two of the same paragraph.\nA new paragraph."
	//   .paraRaw: "Line one.\n                    Line two.\n                    Line three."
	//   .prices: [2, 4, 6, 8]
	//   .probe1: <template>
	//     "{want_array(none)}"
	//   .probe2: <template>
	//     "{.deposit == none}"
	//   .probe3: <template>
	//     "{if .deposit { \"set\" } else { \"missing\" }}"
	//   .probe4: <template>
	//     "{.deposit == none ? \"none\" : \"set\"}"
	//   .ratio: 0.5
	//   .realLen: <template>
	//     "{builtin.len(\"abc\")}"
	//   .rem: <template>
	//     "{7 % 2}"
	//   .report: <template>
	//     "There are {.knives + .forks} utensils."
	//   .scalarIsArr: <template>
	//     "{is_array(want_array(7))}"
	//   .scalarLen: <template>
	//     "{len(want_array(7))}"
	//   .scalarWrapped: <template>
	//     "{want_array(7)}"
	//   .shadowDemo: <template>
	//     "{len: \"abc\"\n    builtin.len(len)         # escape: the real built-in reads the local string -> 3}"
	//   .singleWrapped: <template>
	//     "{want_array(room)}"
	//   .snapshot: <template>
	//     "{clone(room)}"
	//   .some: <template>
	//     "{describe(.knives)}"
	//   .startsWithK: <template>
	//     "{.name.startsWith(\"K\")}"
	//   .stock: {forks: 2, knives: 5}
	//   .stockKeys: <template>
	//     "{keys(kitchen.stock)}"
	//   .stockTotal: <template>
	//     "{sum: 0\n    for k in kitchen.stock {\n        sum = sum + kitchen.stock[k]\n    }\n    sum}"
	//   .t0: <template>
	//     "{not none}"
	//   .t1: <template>
	//     "{not false}"
	//   .t2: <template>
	//     "{not \"\"}"
	//   .t3: <template>
	//     "{if 0 { \"yes\" } else { \"no\" }}"
	//   .t4: <template>
	//     "{none or \"hello\"}"
	//   .t5: <template>
	//     "{false and \"x\"}"
	//   .tagCount: <template>
	//     "{len(.tags)}"
	//   .tagList: <template>
	//     "{.tags}"
	//   .tags: ["quiet", "dark"]
	//   .tagsIsArr: <template>
	//     "{is_array(.tags)}"
	//   .tagsType: <template>
	//     "{type_of(.tags)}"
	//   .truncated: <template>
	//     "{int(3.14)}"
	//   .undeclared: none
	//   .uptoThree: <template>
	//     "{s: \"\"\n    for x in 10 {\n        if x == 3 { break }     # stop at 3\n        s = s + str(x)\n    }\n    s                           # \"012\"}"
	//   .verbsInGame: <template>
	//     "{find_by_ancestor(verb)}"
	//   .verdict: <template>
	//     "{if .knives > 0 and .forks > 0 {\n        \"stocked\"\n    } else {\n        \"empty\"\n    }}"
	//   .verdictShort: <template>
	//     "{.knives > 0 and .forks > 0 ? \"stocked\" : \"empty\"}"
	//   .visited: false
	//   .words: <template>
	//     "{\"a b c\".split(\" \")}"
	//
	// look: @verb
	//   .action: target => {
	//     if target != none {
	//         target.desc
	//     } else {
	//         "You look around."
	//     }
	// }
	//   .names: ["look", "осмотреться"]
	//
	// player: @room
	//   .inventory: {}
	//
	// room:
	//   .desc: "A bare room."
	//   .level: 3
	//   .name: "Room"
	//
	// shelf: @item
	//   .holds: [@book]
	//
	// silverKey: @item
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
	// verb:
	//   .action: cmd => "unimplemented"
	//   .names: []
	//
	// function countOr: x => { len(want_array(x)) }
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
