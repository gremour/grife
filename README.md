# Description

Interactive Fiction games engine primarily designed to support languages with grammatical cases (such as Russian) and
more. The aim is to make it very flexible.

Source files use custom declarative language called "grife" (lowercased), stands for GRemour's Interactive Fiction Engine. 

It is somewhat aimed at authors with programming skills, but with rich standard library and simple conventions,
it should be possible to be used by people without programming skills. 

This is in the early stage of development right now. What is done:

- Architecture and design;
- Parser implementation for data layer;
- Parser implementation for code layer;
- Interpreter (code evaluation);
- Basic executor to execute very basic game example, anong with example game (verification postponed until player implementation);
- Serializer to save/load parsed state to/from binary file for released games and game saves;
- `grifec` compiler that translates a list of `.grife` files into binary release file to play with (future) player.

# Disclaimer

TL;DR:

Bad news: this project is written by AI. And I am (was, to be precise) very skeptic about the idea to let AI write code. This file, however is written by me in person, so, please follow on.

Good news: I am experienced software developer and Go language enthusiast with a lot of programming experience, I follow
all the reasoning of the LLM and correct it when it's wrong (this is very rare). I'm driving "what" it makes to the smallest
detail, and leaving it to decide on "how", which it does well. And I'm going
to create a test on every language feature and every feature of standard library, to make sure they work. 

## Why

I've tried to implement this project by hand several years ago. I've been stuck at implementing interpreter of the language because
of different obstacles and complexities: the parser was based on [participle](https://github.com/alecthomas/participle) with regexp parsing, and it became hard when I dived into parsing of language synthax. Although I've progressed a lot, I've lost motivation and abandoned it. 

I have faith in this, and it wouldn't be done if I would try to make it by hand. Please understand.
