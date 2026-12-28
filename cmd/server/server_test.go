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
	"github.com/gremour/grife/internal/web"
	"github.com/gremour/grife/model"
	"github.com/gremour/grife/parser"
	"github.com/gremour/grife/serializer"
)

// makeGame builds the gob bytes of a minimal *valid* game, for exercising the
// HTTP transport layer. The `game` object is a plain, parentless declaration
// carrying the title/author/extra/desc/tags metadata (no singleton base or
// parent chain under the override model). The library/session semantics
// themselves are tested in internal/web; here we only verify routing and JSON
// payloads.
func makeGame(t *testing.T, title, author string, tags []string) []byte {
	t.Helper()
	st := model.NewState()
	game := model.NewObject("game", nil)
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
	var decoded []web.Game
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
		Turn    web.TurnBundle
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
	var turn web.TurnBundle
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

// TestUploadAddsGame checks the upload route end to end: a valid .grifegm is
// persisted to the games folder and appears in the library immediately, and
// hostile inputs (bad name, re-upload, non-game bytes) are rejected without
// touching the folder.
func TestUploadAddsGame(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "alpha", makeGame(t, "Alpha Quest", "Alice", nil))
	mux, _ := newApp(dir)

	// Upload a valid game as multipart form field "game".
	body := newUploadBody(t, "beta.grifegm", makeGame(t, "Beta Runner", "Bob", []string{"fast"}))
	req := httptest.NewRequest("POST", "/api/upload", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+uploadBoundary)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("POST /api/upload = %d: %s", rec.Code, rec.Body.String())
	}
	var g web.Game
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	if g.Name != "beta" || g.Title != "Beta Runner" {
		t.Fatalf("uploaded game = %+v", g)
	}
	// File really landed in the folder.
	if _, err := os.Stat(filepath.Join(dir, "beta.grifegm")); err != nil {
		t.Fatalf("uploaded file missing: %v", err)
	}
	// And now the library serves it.
	if rec := doRequest(mux, "GET", "/api/games", ""); !strings.Contains(rec.Body.String(), "Beta Runner") {
		t.Fatalf("library does not list the uploaded game: %s", rec.Body.String())
	}

	// Re-uploading the same game -> 409 conflict, not a silent overwrite.
	req = httptest.NewRequest("POST", "/api/upload", newUploadBody(t, "beta.grifegm", makeGame(t, "Beta Runner", "Bob", nil)))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+uploadBoundary)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate upload = %d, want 409", rec.Code)
	}

	// Hostile name (path traversal): it must be neutralised to its base name and
	// written safely *inside* the games folder, never outside it. The client
	// file name is reduced via filepath.Base before persisting.
	req = httptest.NewRequest("POST", "/api/upload", newUploadBody(t, "../../evil.grifegm", makeGame(t, "Evil", "X", nil)))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+uploadBoundary)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("traversal name with a safe base should be accepted, got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.grifegm")); err != nil {
		t.Fatalf("traversal upload did not land as its base name in the folder: %v", err)
	}

	// Non-.grifegm extension -> rejected.
	req = httptest.NewRequest("POST", "/api/upload", newUploadBody(t, "evil.txt", []byte("nope")))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+uploadBoundary)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code == 200 {
		t.Fatal("non-grifegm upload must be rejected")
	}

	// Valid name but not a real game -> rejected.
	req = httptest.NewRequest("POST", "/api/upload", newUploadBody(t, "garbage.grifegm", []byte("not a game")))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+uploadBoundary)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code == 200 {
		t.Fatal("garbage .grifegm upload must be rejected")
	}

	// Only real games landed: alpha, beta, and the neutralised evil.
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 3 {
		t.Fatalf("folder contents = %v, want alpha, beta and evil", names)
	}
}

// uploadBoundary is the multipart boundary used by newUploadBody.
const uploadBoundary = "grifetestboundary"

// newUploadBody builds multipart form bytes with the given file name + content
// under field "game", matching the server's expected schema.
func newUploadBody(t *testing.T, filename string, content []byte) *strings.Reader {
	t.Helper()
	var b strings.Builder
	b.WriteString("--" + uploadBoundary + "\r\n")
	b.WriteString("Content-Disposition: form-data; name=\"game\"; filename=\"" + filename + "\"\r\n")
	b.WriteString("Content-Type: application/octet-stream\r\n\r\n")
	b.Write(content)
	b.WriteString("\r\n--" + uploadBoundary + "--\r\n")
	return strings.NewReader(b.String())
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
!player:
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

// TestTurnExitIsTerminal checks over HTTP that once a turn reports Exit the
// session becomes terminal: a later turn is an empty no-op.
func TestTurnExitIsTerminal(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "exitgame", makeExitGame(t))
	mux, _ := newApp(dir)

	rec := doRequest(mux, "POST", "/api/games/exitgame/session", "")
	var start struct {
		Session string
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &start)

	rec = doRequest(mux, "POST", "/api/sessions/"+start.Session+"/turn", `{"command":"выход"}`)
	var turn web.TurnBundle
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

// TestTurnCommentAndBlank checks over HTTP the edge turns: a reviewer comment
// ("> ...") is never sent to the executor and yields an empty bundle; a blank
// line is a turn with an empty result (no error), not a crash.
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
	var turn web.TurnBundle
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
