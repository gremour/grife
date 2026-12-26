// Command grifec compiles .grife sources into a release GOB binary.
//
// It reads the given source files through the parser, then runs the executor's
// game validation — the same check the executor performs when a game starts —
// so a game that would break at runtime is rejected at build time. On success it
// writes the serialized State to the -o file. grifec is the gate between the
// author's sources and a released, playable game.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
	"github.com/gremour/grife/serializer"
)

// version is the release version, stamped at build time by the release scripts
//
//	go build -ldflags "-X main.version=<ver>"
//
// and shown appended to the first line of the usage text (on -h or a missing
// required argument). It is "dev" for ad-hoc builds not made by those scripts.
var version = "dev"

func main() {
	out := flag.String("o", "", "path of the .grifegm file to write (required)")
	flag.Usage = defaultUsage
	flag.Parse()

	if *out == "" || flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}

	files, err := collectSources(flag.Args())
	if err != nil {
		fail("%v", err)
	}

	p := parser.New()
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			fail("%v", err)
		}
		if err := p.AddFile(filepath.Base(f), data); err != nil {
			fail("%v", err)
		}
	}
	st, err := p.Finalize()
	if err != nil {
		fail("%v", err)
	}

	// Release-time validation: reject anything that would break the executor at
	// runtime. This is intentionally not a parser concern (the parser stays
	// game-agnostic), so grifec reuses the executor's own contract check.
	if err := executor.Validate(st); err != nil {
		fail("invalid game: %v", err)
	}
	if err := checkSingletons(st); err != nil {
		fail("invalid game: %v", err)
	}
	if err := validateVersion(st); err != nil {
		fail("invalid game: %v", err)
	}
	// Stamp the compiler's own version into `game.compiled` so every release
	// binary (and its manifest) records which compiler built it.
	stampCompiled(st, version)

	// Compile-time hook: fill in derived data (case forms, etc.) before the
	// state is frozen into the release binary.
	if _, dbg, err := executor.OnCompile(st); err != nil {
		for _, d := range dbg {
			fmt.Fprintf(os.Stderr, "%s\n", d)
		}
		fail("on_compile: %v", err)
	}

	data, err := serializer.Marshal(st)
	if err != nil {
		fail("serialize: %v", err)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		fail("%v", err)
	}

	// Write the game manifest next to the game file. It carries the game's
	// metadata (title/author/extra) from its `*game` inheritor in a JSON file
	// meant to travel with the game, e.g. so a future game library can list and
	// describe games without loading the whole state.
	if err := writeManifest(*out, st); err != nil {
		fail("manifest: %v", err)
	}
	fmt.Printf("grifec: validated %d source file(s) and wrote %s\n", len(files), *out)
}

// collectSources expands the command-line source arguments into the list of
// .grife files to compile. A plain file argument is used as-is. A directory
// argument contributes every `.grife` file directly inside it (non-recursive),
// in the directory's sorted order, so a growing library can be split across
// files beneath one directory and passed to grifec by naming the directory.
func collectSources(args []string) ([]string, error) {
	var files []string
	for _, arg := range args {
		info, err := os.Stat(arg)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, arg)
			continue
		}
		entries, err := os.ReadDir(arg) // entries are sorted by filename
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if strings.HasSuffix(e.Name(), ".grife") {
				files = append(files, filepath.Join(arg, e.Name()))
			}
		}
	}
	return files, nil
}

// manifest is the on-disk JSON shape: the game metadata fields as plain
// strings (field names with the leading dot dropped). It carries what a game
// library needs without loading the whole state: the author-set fields
// (title/author/extra/desc/lang/tags/version) plus the compiler stamp so the
// web interface can display and sort on them.
type manifest struct {
	Title    string   `json:"title"`
	Author   string   `json:"author"`
	Extra    string   `json:"extra"`
	Desc     string   `json:"desc"`
	Lang     string   `json:"lang"`
	Tags     []string `json:"tags"`
	Version  string   `json:"version"`
	Compiled string   `json:"compiled"`
}

// writeManifest derives the manifest path from the game's own path — the same
// directory and base name, with a `.json` extension (game.grifegm ->
// game.json) — and writes the `*game` metadata there. It is an error only if
// reading the metadata fails; a game without a `*game` object simply yields an
// empty manifest.
func writeManifest(gamePath string, st *model.State) error {
	dir := filepath.Dir(gamePath)
	base := filepath.Base(gamePath)
	ext := filepath.Ext(base)
	jsonPath := filepath.Join(dir, strings.TrimSuffix(base, ext)+".json")

	m, err := readManifest(st)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(jsonPath, data, 0o644)
}

// readManifest extracts the game metadata from the state as plain strings and
// an array of tags, taken from the author's `*game` inheritor (see
// executor.GameObject), so the overrides land in the manifest rather than the
// stdlib defaults. Each string field is optional: a missing game object or a
// missing/none field yields "". A field whose value is not a string yields an
// error, since the manifest cannot represent it faithfully.
func readManifest(st *model.State) (*manifest, error) {
	m := &manifest{}
	g := executor.GameObject(st)
	if g == nil {
		return m, nil
	}
	for _, f := range []struct {
		field string
		dst   *string
	}{
		{"title", &m.Title},
		{"author", &m.Author},
		{"extra", &m.Extra},
		{"desc", &m.Desc},
		{"lang", &m.Lang},
		{"version", &m.Version},
		{"compiled", &m.Compiled},
	} {
		v, ok := st.Lookup(g, f.field)
		if !ok || v == nil || v.Kind == model.KindNone {
			continue
		}
		if v.Kind != model.KindString {
			return nil, fmt.Errorf("game.%s must be a string to go in the manifest, got %s", f.field, v.Kind)
		}
		*f.dst = v.Str
	}
	m.Tags = fieldTags(st, g)
	return m, nil
}

// fieldTags reads `tags` from the game object: an array of strings, or a single
// naked value (`tags: demo`), or nil when absent.
func fieldTags(st *model.State, g *model.Object) []string {
	if g == nil {
		return nil
	}
	v, ok := st.Lookup(g, "tags")
	if !ok || v == nil {
		return nil
	}
	switch v.Kind {
	case model.KindString:
		if v.Str != "" {
			return []string{v.Str}
		}
		return nil
	case model.KindArray:
		var out []string
		for _, e := range v.Array {
			if e != nil && e.Kind == model.KindString && e.Str != "" {
				out = append(out, e.Str)
			}
		}
		return out
	}
	return nil
}

// semverRE matches a Semantic Version with an optional leading "v" (so both
// `2.15.0` and `v2.15.0` are accepted): MAJOR.MINOR.PATCH, with optional
// `-prerelease` and `+build` suffixes per SemVer 2.0.0.
var semverRE = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

// validateVersion checks that `game.version` (from the author's `*game`
// inheritor) is a valid Semantic Version if non-empty. A missing or `none`
// version is accepted (nothing to check); an invalid one rejects the build.
func validateVersion(st *model.State) error {
	g := executor.GameObject(st)
	if g == nil {
		return nil
	}
	v, ok := st.Lookup(g, "version")
	if !ok || v == nil || v.Kind == model.KindNone {
		return nil
	}
	if v.Kind != model.KindString {
		return fmt.Errorf("game.version must be a string (SemVer like %q), got %s", "v2.15.0", v.Kind)
	}
	if v.Str != "" && !semverRE.MatchString(v.Str) {
		return fmt.Errorf("game.version %q is not a valid Semantic Version (want e.g. %q)", v.Str, "v2.15.0")
	}
	return nil
}

// stampCompiled records the compiler version in `game.compiled` on the game
// object, so it is frozen into the release binary and written to the manifest.
func stampCompiled(st *model.State, compiled string) {
	if g := executor.GameObject(st); g != nil {
		g.Fields["compiled"] = &model.Value{Kind: model.KindString, Str: compiled}
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "grifec: "+format+"\n", args...)
	os.Exit(1)
}

// checkSingletons verifies, for every singleton base (an object id with a
// leading '*', e.g. `*game`, `*player`), that the state declares exactly one
// direct inheritor, named after the base without its '*'. This is release-time
// (compiler) validation only: the executor is deliberately lenient and falls
// back to the base when no inheritor is present (raw states and tests), but a
// released game must declare each singleton exactly once so its hooks, the
// manifest and relative references are unambiguous.
func checkSingletons(st *model.State) error {
	for _, o := range st.Objects() {
		if !strings.HasPrefix(o.ID, "*") {
			continue
		}
		name := strings.TrimPrefix(o.ID, "*")
		var direct []*model.Object
		for _, c := range st.Objects() {
			if c.ID == o.ID {
				continue
			}
			for _, par := range c.Parents {
				if par == o.ID {
					direct = append(direct, c)
					break
				}
			}
		}
		switch len(direct) {
		case 0:
			return fmt.Errorf("no object inherits %s; declare exactly one, e.g. '%s: %s'", o.ID, name, o.ID)
		case 1:
			if direct[0].ID != name {
				return fmt.Errorf("the inheritor of %s must be named %q, got %q", o.ID, name, direct[0].ID)
			}
		default:
			names := make([]string, len(direct))
			for i, d := range direct {
				names[i] = d.ID
			}
			return fmt.Errorf("%d objects inherit %s (%s); want exactly one", len(direct), o.ID, strings.Join(names, ", "))
		}
	}
	return nil
}

// defaultUsage prints the help: a one-line description, then the standard
// "Usage of <prog>:" header and the registered flags via flag.PrintDefaults().
// Delegating the flag list to the flag package keeps it in sync with the actual
// flag definitions instead of a hand-written block.
func defaultUsage() {
	fmt.Fprintf(os.Stderr, "Compiler for interactive fiction 'grife' language. Version %s\n", version)
	fmt.Fprintf(os.Stderr, "Usage:\n%s [flags] file1.grife [file2.grife ...] \n", os.Args[0])
	fmt.Fprintf(os.Stderr, "Also Works on directories:\n%s [flags] dir1 [dir2 ...] \n", os.Args[0])
	fmt.Fprintln(os.Stderr, "Flags:")
	flag.PrintDefaults()
}
