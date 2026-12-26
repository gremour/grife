package web

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/serializer"
)

// Game is one entry of the library table. Metadata is taken from the game's own
// `*game` inheritor (title/author/extra/desc/lang/tags) and then any fields
// present in the optional sibling `<name>.json` manifest are overlaid on top —
// the manifest is the release artifact the compiler writes next to the
// `.grifegm` (see grifec), so it can carry more or newer info without loading
// the whole state. Fields without a manifest fall back to the state values.
type Game struct {
	Name     string   `json:"name"`     // file stem, used as the game's route id
	File     string   `json:"file"`     // file name in the library folder
	Title    string   `json:"title"`    // *game.title
	Author   string   `json:"author"`   // *game.author
	Extra    string   `json:"extra"`    // *game.extra (free-form blurb, e.g. a tagline)
	Desc     string   `json:"desc"`     // *game.desc (short description)
	Lang     string   `json:"lang"`     // *game.lang (language code)
	Tags     []string `json:"tags"`     // *game.tags
	Version  string   `json:"version"`  // *game.version (SemVer)
	Compiled string   `json:"compiled"` // *game.compiled (compiler version, stamped at build)
	Size     int64    `json:"size"`     // .grifegm size in bytes
}

// gameManifest mirrors the on-disk `<name>.json` shape written by grifec.
type gameManifest struct {
	Title    string   `json:"title"`
	Author   string   `json:"author"`
	Extra    string   `json:"extra"`
	Desc     string   `json:"desc"`
	Lang     string   `json:"lang"`
	Tags     []string `json:"tags"`
	Version  string   `json:"version"`
	Compiled string   `json:"compiled"`
}

// SizeHuman returns the file size as human-readable text (e.g. "53.99 KiB"),
// switching to binary units as the value grows: bytes < 1000 shown as-is,
// then KiB / MiB / GiB once the byte count exceeds 999 of the lower unit.
func (g Game) SizeHuman() string {
	return humanSize(g.Size)
}

// humanSize formats a byte count using binary prefixes (KiB = 1024). sub-1000
// byte sizes are plain "N B"; larger values switch to the next unit once they
// exceed 999 of the lower unit. Fractional digits are shown only as needed,
// up to three places, with trailing zeros trimmed (55289 B -> "53.99 KiB").
func humanSize(n int64) string {
	const k = int64(1024)
	units := []string{"B", "KiB", "MiB", "GiB"}
	value := float64(n)
	unit := 0
	for value >= 1000 && unit < len(units)-1 {
		value /= float64(k)
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%s %s", trimTrailing(value, 3), units[unit])
}

// trimTrailing formats value with up to maxDec decimals, trimming trailing
// zeros and a trailing dot (e.g. 53.9931640625 -> "53.993").
func trimTrailing(value float64, maxDec int) string {
	s := strconv.FormatFloat(value, 'f', maxDec, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

// LoadLibrary scans dir for `*.grifegm` files and builds the library index by
// unmarshalling each game and reading its metadata. A file that cannot be
// loaded is skipped, not fatal, so one broken game does not sink the library.
func LoadLibrary(dir string) ([]Game, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var games []Game
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".grifegm") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			log.Printf("skip %s: read: %v", e.Name(), err)
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".grifegm")
		st, err := serializer.Unmarshal(data)
		if err != nil {
			log.Printf("skip %s: decode: %v", e.Name(), err)
			continue
		}
		game := buildGame(name, data, st)
		applyManifest(&game, dir, name)
		games = append(games, game)
	}
	sortGames(games)
	return games, nil
}

// sortGames orders the library by title (case-insensitive), the default order
// until client-side sorting lands.
func sortGames(games []Game) {
	sort.Slice(games, func(i, j int) bool {
		return strings.ToLower(games[i].Title) < strings.ToLower(games[j].Title)
	})
}

// buildGame assembles the library entry for a decoded state with the given file
// stem. File is always `<name>.grifegm`; manifest overrides (if any) are applied
// separately. The JSON directory used by the CGI index is read from state.
func buildGame(name string, data []byte, st *model.State) Game {
	gameObj := executor.GameObject(st)
	return Game{
		Name:     name,
		File:     name + ".grifegm",
		Title:    fieldString(st, gameObj, "title"),
		Author:   fieldString(st, gameObj, "author"),
		Extra:    fieldString(st, gameObj, "extra"),
		Desc:     fieldString(st, gameObj, "desc"),
		Lang:     fieldString(st, gameObj, "lang"),
		Tags:     fieldTags(st, gameObj, "tags"),
		Version:  fieldString(st, gameObj, "version"),
		Compiled: fieldString(st, gameObj, "compiled"),
		Size:     int64(len(data)),
	}
}

// applyManifest overlays a game's sibling `<name>.json` manifest (written by
// grifec) onto the state-derived Game. A missing manifest — or an unreadable or
// invalid one — is not fatal: it logs and leaves the state values intact, so a
// bare `.grifegm` still lists fine. Only non-empty manifest fields override.
func applyManifest(g *Game, dir, name string) {
	data, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		return
	}
	var m gameManifest
	if err := json.Unmarshal(data, &m); err != nil {
		log.Printf("game %s: bad manifest: %v", name, err)
		return
	}
	if m.Title != "" {
		g.Title = m.Title
	}
	if m.Author != "" {
		g.Author = m.Author
	}
	if m.Extra != "" {
		g.Extra = m.Extra
	}
	if m.Desc != "" {
		g.Desc = m.Desc
	}
	if m.Lang != "" {
		g.Lang = m.Lang
	}
	if m.Version != "" {
		g.Version = m.Version
	}
	if m.Compiled != "" {
		g.Compiled = m.Compiled
	}
	if len(m.Tags) > 0 {
		g.Tags = m.Tags
	}
}

// LoadGame reads, decodes and validates a single `.grifegm` file into a fresh
// model.State ready to drive a session. It is used by the HTTP and desktop
// entry points to confirm a game is valid before starting a session.
func LoadGame(path string) (*model.State, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	st, err := serializer.Unmarshal(data)
	if err != nil {
		return nil, err
	}
	if err := executor.Validate(st); err != nil {
		return nil, err
	}
	return st, nil
}

// ParseGame validates raw `.grifegm` bytes as a game (decodes and runs the full
// validator) and returns its library entry. It is the upload path's gate: a file
// that parses and validates may be persisted; anything else is rejected before
// it ever touches the games folder.
func ParseGame(name string, data []byte) (Game, error) {
	if !GameStemValid(name) {
		return Game{}, fmt.Errorf("invalid game name %q", name)
	}
	st, err := serializer.Unmarshal(data)
	if err != nil {
		return Game{}, fmt.Errorf("not a valid game file: %w", err)
	}
	if err := executor.Validate(st); err != nil {
		return Game{}, fmt.Errorf("game failed validation: %w", err)
	}
	return buildGame(name, data, st), nil
}

// SaveGame validates raw upload bytes as a game and — only if valid — atomically
// persists it into dir under a safe stem derived from filename (so a hostile name
// can never escape the games folder). Refuses to overwrite an existing game.
// It returns the library entry for the newly saved game.
func SaveGame(dir, filename string, data []byte) (Game, error) {
	if !strings.HasSuffix(strings.ToLower(filename), ".grifegm") {
		return Game{}, fmt.Errorf("file name must end in .grifegm")
	}
	stem := strings.TrimSuffix(filepath.Base(filename), ".grifegm")
	if stem == "" {
		return Game{}, fmt.Errorf("empty game stem")
	}
	if len(data) == 0 {
		return Game{}, fmt.Errorf("empty upload")
	}
	game, err := ParseGame(stem, data)
	if err != nil {
		return Game{}, err
	}
	dest := filepath.Join(dir, game.File) // "<stem>.grifegm", normalised by ParseGame
	if _, err := os.Stat(dest); err == nil {
		return Game{}, fmt.Errorf("game %q already exists", game.Name)
	} else if !os.IsNotExist(err) {
		return Game{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Game{}, err
	}
	tmp, err := os.CreateTemp(dir, ".grife-upload-")
	if err != nil {
		return Game{}, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return Game{}, err
	}
	if err := tmp.Close(); err != nil {
		return Game{}, err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return Game{}, err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return Game{}, err
	}
	return game, nil
}

// GameStemValid reports whether stem is acceptable as a game file stem: it must
// be non-empty and consist only of the route-safe characters validName allows
// (letters, digits, `-`, `_`, and non-ASCII). This blocks path traversal ("..",
// "/", ".") and other hostile names from ever reaching the filesystem.
func GameStemValid(stem string) bool {
	if stem == "" {
		return false
	}
	for _, r := range stem {
		if !(r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127) {
			return false
		}
	}
	return true
}

// fieldString reads a string field (quoted or unquoted declarative value) from
// an object, walking its inheritance chain, or "" when absent.
func fieldString(st *model.State, o *model.Object, f string) string {
	if o == nil {
		return ""
	}
	v, ok := st.Lookup(o, f)
	if !ok || v == nil {
		return ""
	}
	if v.Kind == model.KindString {
		return v.Str
	}
	return ""
}

// fieldTags reads `tags` from an object: an array of strings, or a single naked
// value (e.g. `tags: demo`), or nil when absent.
func fieldTags(st *model.State, o *model.Object, f string) []string {
	if o == nil {
		return nil
	}
	v, ok := st.Lookup(o, f)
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
