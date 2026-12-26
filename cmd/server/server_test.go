package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gremour/grife/executor"
	"github.com/gremour/grife/internal/grifetest"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
	"github.com/gremour/grife/serializer"
)

// makeGame builds the gob bytes of a minimal *valid* game: a `game` object
// inheriting `*game` carrying the title/author/extra/desc/tags metadata, plus a
// player at a starting room so it passes executor.Validate (which the play route
// runs).
func makeGame(t *testing.T, title, author string, tags []string) []byte {
	t.Helper()
	st := model.NewState()
	st.ObjectMap["*game"] = model.NewObject("*game", nil)
	game := model.NewObject("game", []string{"*game"})
	game.Fields["title"] = &model.Value{Kind: model.KindString, Str: title}
	game.Fields["author"] = &model.Value{Kind: model.KindString, Str: author}
	game.Fields["extra"] = &model.Value{Kind: model.KindString, Str: title + " extra"}
	game.Fields["desc"] = &model.Value{Kind: model.KindString, Str: "About " + title}
	game.Fields["version"] = &model.Value{Kind: model.KindString, Str: "v1.0.0"}
	game.Fields["compiled"] = &model.Value{Kind: model.KindString, Str: "dev"}
	var arr []*model.Value
	for _, s := range tags {
		arr = append(arr, &model.Value{Kind: model.KindString, Str: s})
	}
	if len(arr) > 0 {
		game.Fields["tags"] = &model.Value{Kind: model.KindArray, Array: arr}
	}
	st.ObjectMap["game"] = game
	// Player with `.location` at a starting room, to satisfy validator.
	room := model.NewObject("room", nil)
	st.ObjectMap["room"] = room
	player := model.NewObject("player", nil)
	player.Fields["location"] = &model.Value{Kind: model.KindRef, Ref: "room"}
	st.ObjectMap["player"] = player
	b, err := serializer.Marshal(st)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

// writeGame writes gob bytes as <name>.grifegm into dir.
func writeGame(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".grifegm"), b, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestLibraryIndex(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "alpha", makeGame(t, "Alpha Quest", "Alice", []string{"puzzle", "short"}))
	writeGame(t, dir, "beta", makeGame(t, "Beta Tale", "Bob", nil))
	// A non-game file is ignored.
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	games, err := loadLibrary(dir)
	if err != nil {
		t.Fatalf("loadLibrary: %v", err)
	}
	if len(games) != 2 {
		t.Fatalf("len = %d, want 2", len(games))
	}
	// Sorted by title (case-insensitive): Alpha before Beta.
	if games[0].Name != "alpha" || games[1].Name != "beta" {
		t.Fatalf("order = [%s %s], want alpha beta", games[0].Name, games[1].Name)
	}
	if games[0].Title != "Alpha Quest" || games[0].Author != "Alice" {
		t.Fatalf("alpha meta = %q / %q", games[0].Title, games[0].Author)
	}
	if games[0].Extra != "Alpha Quest extra" || games[0].Desc != "About Alpha Quest" {
		t.Fatalf("alpha extra/desc = %q / %q", games[0].Extra, games[0].Desc)
	}
	if len(games[0].Tags) != 2 || games[0].Tags[1] != "short" {
		t.Fatalf("alpha tags = %v", games[0].Tags)
	}
	if len(games[1].Tags) != 0 {
		t.Fatalf("beta tags = %v, want empty", games[1].Tags)
	}
	if games[0].Version != "v1.0.0" || games[0].Compiled != "dev" {
		t.Fatalf("alpha version/compiled = %q / %q", games[0].Version, games[0].Compiled)
	}
}

func TestServerRoutes(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "alpha", makeGame(t, "Alpha Quest", "Alice", []string{"puzzle"}))
	mux, games := newApp(dir)
	if len(games) != 1 {
		t.Fatalf("newApp games = %d, want 1", len(games))
	}

	// Index page renders the game title.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 {
		t.Fatalf("GET / = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Alpha Quest") {
		t.Fatalf("index must contain the game title")
	}

	// JSON endpoint.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/games", nil))
	if rec.Code != 200 {
		t.Fatalf("GET /api/games = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type = %q", ct)
	}
	var decoded []Game
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	if len(decoded) != 1 || decoded[0].Title != "Alpha Quest" || decoded[0].Extra != "Alpha Quest extra" || len(decoded[0].Tags) != 1 {
		t.Fatalf("json games = %+v", decoded)
	}

	// Stylesheet.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/style.css", nil))
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("style.css = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Play route accepts a known game and 404s otherwise.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/play/alpha", nil))
	if rec.Code != 200 {
		t.Fatalf("GET /play/alpha = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/play/nope", nil))
	if rec.Code != 404 {
		t.Fatalf("GET /play/nope = %d, want 404", rec.Code)
	}
}

func TestServerMissingFolderServesEmpty(t *testing.T) {
	dir := t.TempDir()
	os.RemoveAll(dir) // guarantee it does not exist
	mux, games := newApp(dir)
	if len(games) != 0 {
		t.Fatalf("missing-folder library must be empty, got %d", len(games))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 {
		t.Fatalf("index on empty library = %d, want 200", rec.Code)
	}
}

func TestHumanSize(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{999, "999 B"},
		{1000, "0.977 KiB"}, // >999 B: switches to KiB even below one full KiB
		{1023, "0.999 KiB"},
		{1024, "1 KiB"},
		{55289, "53.993 KiB"},
		{112375, "109.741 KiB"},
		{1536, "1.5 KiB"},
		{1048576, "1 MiB"},
		{1887436, "1.8 MiB"},
		{1073741824, "1 GiB"},
	}
	for _, c := range cases {
		if got := humanSize(c.n); got != c.want {
			t.Errorf("humanSize(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

// TestManifestOverlay checks that a sibling `<name>.json` manifest written by
// grifec overlays (and can thus augment) the metadata read from the game state.
func TestManifestOverlay(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "alpha", makeGame(t, "Alpha Quest", "Alice", []string{"puzzle"}))
	// Manifest overrides version/compiled/tags and adds lang.
	m := `{
  "title": "Alpha Quest",
  "author": "Alice",
  "extra": "Alpha Quest extra",
  "desc": "About Alpha Quest",
  "lang": "ru",
  "tags": ["newtag"],
  "version": "v2.0.0",
  "compiled": "v1.9.0"
}`
	if err := os.WriteFile(filepath.Join(dir, "alpha.json"), []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
	games, err := loadLibrary(dir)
	if err != nil {
		t.Fatalf("loadLibrary: %v", err)
	}
	if len(games) != 1 {
		t.Fatalf("len = %d, want 1", len(games))
	}
	g := games[0]
	if g.Version != "v2.0.0" || g.Compiled != "v1.9.0" || g.Lang != "ru" {
		t.Fatalf("overlay version/compiled/lang = %q/%q/%q", g.Version, g.Compiled, g.Lang)
	}
	if len(g.Tags) != 1 || g.Tags[0] != "newtag" {
		t.Fatalf("overlay tags = %v, want [newtag]", g.Tags)
	}

	// A missing manifest leaves the state-derived values intact (no crash).
	os.Remove(filepath.Join(dir, "alpha.json"))
	games, err = loadLibrary(dir)
	if err != nil {
		t.Fatalf("loadLibrary after removing manifest: %v", err)
	}
	if len(games) != 1 {
		t.Fatalf("len after removing manifest = %d, want 1", len(games))
	}
	if games[0].Version != "v1.0.0" || games[0].Tags[0] != "puzzle" {
		t.Fatalf("state fallback version/tags = %q/%v", games[0].Version, games[0].Tags)
	}
}

// doRequest is a tiny helper: it runs req through mux and returns the recorder.
func doRequest(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestSessionCreateAndTurn(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "alpha", makeGame(t, "Alpha Quest", "Alice", []string{"puzzle"}))
	mux, _ := newApp(dir)

	// Player page is served.
	rec := doRequest(mux, "GET", "/play/alpha", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "data-game=\"alpha\"") {
		t.Fatalf("GET /play/alpha = %d, bad page", rec.Code)
	}

	// Create a session: returns an opaque id plus a (startup) turn bundle.
	rec = doRequest(mux, "POST", "/api/games/alpha/session", "")
	if rec.Code != 200 {
		t.Fatalf("POST session = %d: %s", rec.Code, rec.Body.String())
	}
	var start struct {
		Session string
		Turn    turnBundle
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil {
		t.Fatalf("decode session response: %v (%s)", err, rec.Body.String())
	}
	if start.Session == "" {
		t.Fatal("session id must be non-empty")
	}

	// Unknown game -> 404.
	if rec := doRequest(mux, "POST", "/api/games/nope/session", ""); rec.Code != 404 {
		t.Fatalf("POST session for unknown game = %d, want 404", rec.Code)
	}

	// Unknown session id -> 404.
	if rec := doRequest(mux, "POST", "/api/sessions/deadbeef/turn", `{"command":"x"}`); rec.Code != 404 {
		t.Fatalf("POST turn unknown session = %d, want 404", rec.Code)
	}

	// A turn with an unknown verb yields a rendered error bundle (the minimal
	// game has no verbs), and does not print result text.
	rec = doRequest(mux, "POST", "/api/sessions/"+start.Session+"/turn", `{"command":"watsisname"}`)
	if rec.Code != 200 {
		t.Fatalf("POST turn = %d: %s", rec.Code, rec.Body.String())
	}
	var turn turnBundle
	if err := json.Unmarshal(rec.Body.Bytes(), &turn); err != nil {
		t.Fatalf("decode turn: %v", err)
	}
	if turn.Err == "" {
		t.Fatalf("unknown verb should produce an error, got bundle %+v", turn)
	}
	if turn.Exit {
		t.Fatalf("unknown verb must not exit the game")
	}

	// Deleting the session then querying it reports unknown.
	if rec := doRequest(mux, "DELETE", "/api/sessions/"+start.Session, ""); rec.Code != 204 {
		t.Fatalf("DELETE session = %d, want 204", rec.Code)
	}
	if rec := doRequest(mux, "POST", "/api/sessions/"+start.Session+"/turn", `{"command":"x"}`); rec.Code != 404 {
		t.Fatalf("turn after delete = %d, want 404", rec.Code)
	}
}

// TestTurnCommentAndBlank checks the edge turns: a reviewer comment ("> ...") is
// never sent to the executor and yields an empty bundle; a blank line is a turn
// with an empty result (no error), not a crash.
func TestTurnCommentAndBlank(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "alpha", makeGame(t, "Alpha Quest", "Alice", nil))
	mux, _ := newApp(dir)

	rec := doRequest(mux, "POST", "/api/games/alpha/session", "")
	var start struct {
		Session string
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &start)

	rec = doRequest(mux, "POST", "/api/sessions/"+start.Session+"/turn", `{"command":"> a reviewer note"}`)
	var turn turnBundle
	if err := json.Unmarshal(rec.Body.Bytes(), &turn); err != nil {
		t.Fatalf("decode comment turn: %v", err)
	}
	if turn.Text != "" || turn.Err != "" {
		t.Fatalf("comment turn should be empty, got %+v", turn)
	}

	// A blank command must not error (executor treats it as a no-op turn).
	rec = doRequest(mux, "POST", "/api/sessions/"+start.Session+"/turn", `{"command":"  "}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &turn)
	if turn.Err != "" {
		t.Fatalf("blank turn produced an error: %+v", turn)
	}
}

// TestTurnExitIsTerminal checks that once a turn reports Exit (the `exit`
// builtin), the session becomes terminal: a later turn is a no-op (empty bundle,
// no text, no error), mirroring the console player's loop which returns at the
// first Exit. It uses a game whose only verb calls `exit`.
func TestTurnExitIsTerminal(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "exitgame", makeExitGame(t))
	mux, _ := newApp(dir)

	rec := doRequest(mux, "POST", "/api/games/exitgame/session", "")
	var start struct {
		Session string
		Turn    turnBundle
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &start)

	rec = doRequest(mux, "POST", "/api/sessions/"+start.Session+"/turn", `{"command":"выход"}`)
	var turn turnBundle
	if err := json.Unmarshal(rec.Body.Bytes(), &turn); err != nil {
		t.Fatalf("decode exit turn: %v", err)
	}
	if !turn.Exit {
		t.Fatalf("verb calling exit should set Exit=true, got %+v", turn)
	}

	// A subsequent turn must not execute anything further.
	rec = doRequest(mux, "POST", "/api/sessions/"+start.Session+"/turn", `{"command":"осмотреться"}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &turn)
	if turn.Text != "" || turn.Err != "" || turn.Exit {
		t.Fatalf("turn after exit should be an empty no-op, got %+v", turn)
	}
}

// makeExitGame builds a playable game with the real stdlib. Its player starts at
// a room, so the stdlib's own `exit` verb ("выход") is available and terminates
// the session when invoked — mirroring the console player's behaviour.
func makeExitGame(t *testing.T) []byte {
	t.Helper()
	p := parser.New()
	grifetest.AddFiles(t, p, "../../stdlib/stdru")
	if err := p.AddFile("game", []byte(`
startroom: room
player: *player
.location: @startroom
`)); err != nil {
		t.Fatalf("AddFile exit game: %v", err)
	}
	st, err := p.Finalize()
	if err != nil {
		t.Fatalf("finalize exit game: %v", err)
	}
	if _, _, err := executor.OnCompile(st); err != nil {
		t.Fatalf("OnCompile exit game: %v", err)
	}
	b, err := serializer.Marshal(st)
	if err != nil {
		t.Fatalf("marshal exit game: %v", err)
	}
	return b
}
