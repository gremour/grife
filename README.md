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
- `grifec` compiler that translates a list of `.grife` files (or folders) into binary release
file `.grifegm` to play with (future) player;
- `congrife` basic console player to play `.grifegm` files.

In progress:

- Tweaking existing features;
- Developing standard library `stdru/*.grife`

TODO list (roadmap): [here](TODO.md)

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

# Grife, the language 

TODO yet.

I'm gonna add section with language design highlights, examples and an exhaustive example file that demonstrates full list of language feature.

It's still a lot to do for the standard library to make it robust and easy to use.

# Usage

First, you need Go language installed in your system: https://go.dev/doc/install .

You can clone project and build with usual go commands:

```
git clone github.com/gremour/grife
cd grife
go build -o grifec ./cmd/grifec
go build -o congrife ./cmd/congrife
```

Or install binaries into your system (they will go into `$GOPATH/bin/`):

```
go install github.com/gremour/grife/cmd/grifec@latest
go install github.com/gremour/grife/cmd/congrife@latest
```

With `grifec`, compile one or more source files into `.grifegm` game:

```
grifec -o testgame.grifegm ./stdlib/stdru ./examples/testgame.grife
```

And run the game with console player `congrife`:

```
congrife -v testgame.grifegm
```

Use `grifec -h` or `congrife -h` to print help on usage (a list of supported flags).

If you're on Linux/Unix, you may need to include `./` before `grifec` or `congrife` command, if you've built
it from source (the commands in the instuction will put binaries into current filder):

```
./grifec -h
```

Note: recommended extension for game files is `.grifegm`. You have to provide full file name explicitly to `grifec`.

When it's ready for release, I will publish pre-compiled executables for Linux and Windows
(I do't have access to MacOS to verify on it). 

# Contribution

For now, I don't accept code contributions. However, issues with feature requests or bug reports are welcome.

