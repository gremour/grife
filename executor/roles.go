package executor

import (
	"strings"

	"github.com/gremour/grife/model"
)

// This file implements the executor's verb/template (role) parser described in
// architecture-stdlib.md §8. A verb's `.template` lists its roles; the executor
// parses the tokens after the verb against those roles (markers, `.of` class
// constraints) and lays the found arguments out in `.template` order for the
// positional `do` call, filling missing roles with `none`.
//
// Marked roles ("на" in `role_go_where`) may also be filled by a bare token
// that satisfies the role's `.of` class — the author "forgot" the preposition.
// In that case the executor reconstructs the command it understood and echoes
// it in parentheses as the first printed line, before the game's own output,
// e.g. `(идти на восток)` for input "идти восток".

// roleResult is the outcome of parsing a verb's arguments against its roles.
type roleResult struct {
	// args holds one value per `.template` role, in template order. Missing
	// roles are materialized as an explicit `none` (architecture-stdlib.md §8.5)
	// so positional binding to `do` stays aligned.
	args []*model.Value
	// corrected is the echo line(s) of the reconstructed command, e.g.
	// `["(идти на восток)"]`. It is non-empty only when a marked role was filled
	// by a bare token (an inferred/forgotten marker).
	corrected []string
	// leftover holds the input tokens that matched no role and no `.of` class.
	// Step routes these either to the `unknown_noun` hook (the token names no
	// object) or to the `bad_noun_role` hook (it names a known object that fits
	// no slot's class).
	leftover []string
}

// parseRoles parses input (the tokens after the verb) against the verb's
// `.template`. verbWord is the verb token as typed by the player, used only when
// echoing the corrected command.
func parseRoles(st *model.State, verb *model.Object, verbWord string, input []string) roleResult {
	roles := listRefs(st, verb, "template")
	m := &roleTokenizer{st: st, tokens: input, used: make([]bool, len(input)), noname: nonAddressableIDs(st)}

	fills := make([]slotFill, len(roles))
	for i, roleID := range roles {
		fills[i] = m.fillRole(roleID)
	}

	args := make([]*model.Value, len(roles))
	parts := make([]string, 0, len(roles))
	anyInferred := false
	for i, f := range fills {
		if !f.filled {
			args[i] = model.NewValueNone()
			continue
		}
		args[i] = model.NewRef(f.objID)
		if f.inferredMarker {
			anyInferred = true
			parts = append(parts, f.marker, f.tokenWord)
		} else {
			parts = append(parts, f.tokenWord)
		}
	}

	var leftover []string
	for i := range input {
		if !m.used[i] {
			leftover = append(leftover, input[i])
		}
	}

	res := roleResult{args: args, leftover: leftover}
	if anyInferred {
		words := make([]string, 0, 1+len(parts))
		words = append(words, verbWord)
		words = append(words, parts...)
		res.corrected = []string{"(" + strings.Join(words, " ") + ")"}
	}
	return res
}

// slotFill is the binding for a single `.template` role.
type slotFill struct {
	filled         bool
	objID          string // resolved object, when filled
	tokenWord      string // the object word the player typed
	inferredMarker bool   // a marked role was filled without its marker
	marker         string // the inferred marker (only when inferredMarker)
}

// roleTokenizer walks the input tokens, tracking which have been consumed by a
// role.
type roleTokenizer struct {
	st     *model.State
	tokens []string
	used   []bool
	// noname holds the ids of helper objects that are referenced by some
	// object's `.name_format` or `.template` (other than that object itself).
	// Such helpers are not addressable by their own name, exactly like a word
	// referenced through a `.syn` (architecture-stdlib.md §6.1): the head noun
	// self-reference keeps its owner addressable, but the descriptor word
	// (e.g. `gray` in `wolf.name_format: @gray, .`) is only a lexeme.
	noname map[string]bool
}

// fillRole tries to match one `.template` role (a leaf or a combined role) to
// the remaining tokens, in two phases. Phase 1: a leaf whose explicit marker
// appears in the input wins — an explicit marker always takes priority over the
// inferred fallback. Phase 2: if no leaf's marker is written out, a leaf may be
// filled by a bare token that satisfies the leaf's `.of` class; for a marked
// leaf this means the marker was forgotten, and it is echoed back (§8.6). A
// bare leaf (no marker) simply takes the first remaining object token.
func (m *roleTokenizer) fillRole(roleID string) slotFill {
	leaves := m.leafRoles(roleID)
	if len(leaves) == 0 {
		return slotFill{}
	}
	// Phase 1: an explicit marker in the input wins. Scan every leaf's marker
	// first, so a leaf whose marker is present is preferred even when an earlier
	// leaf could fill the same argument by inferring its own marker — otherwise
	// the written-out marker would be left over as an unmatched noun (e.g. in a
	// combined onto role, "на бу мешок" must not let the "на" leaf swallow the
	// argument and strand the explicit "в" of "в лодку").
	if f, ok := m.fillExplicitMarker(leaves); ok {
		return f
	}
	// Phase 2: infer a forgotten marker (or fill a bare leaf) with the first
	// remaining token that fits the leaf's `.of` class.
	for _, leafID := range leaves {
		leaf := m.st.Get(leafID)
		if leaf == nil {
			continue
		}
		of := m.roleClass(leaf)
		names := listStrings(m.st, leaf, "names")
		if obj, idx, multi, n := m.nextFitting(of); obj != nil {
			m.consume(idx, idx+n-1)
			inf := len(names) > 0
			var marker string
			if inf {
				marker = strings.Join(names, " ")
			}
			word := m.tokens[idx]
			if multi {
				word = strings.Join(m.tokens[idx:idx+n], " ")
			}
			return slotFill{filled: true, objID: obj.ID, tokenWord: word, inferredMarker: inf, marker: marker}
		}
	}
	return slotFill{}
}

// fillExplicitMarker tries, for each leaf in turn, to fill it using a marker
// that is written out in the input: the leaf's marker sequence at some position,
// followed by an object token whose object fits the leaf's `.of` class (either a
// multiword name phrase or a single word). Returns false when no leaf's marker
// is present (or the token behind a present marker is unusable).
func (m *roleTokenizer) fillExplicitMarker(leaves []string) (slotFill, bool) {
	for _, leafID := range leaves {
		leaf := m.st.Get(leafID)
		if leaf == nil {
			continue
		}
		names := listStrings(m.st, leaf, "names")
		if len(names) == 0 {
			continue
		}
		of := m.roleClass(leaf)
		// Prefer an explicit marker sequence in the input.
		if pos := m.findMarker(names); pos >= 0 {
			objIdx := pos + len(names)
			if objIdx < len(m.tokens) && !m.used[objIdx] {
				// A multiword name phrase takes priority over a single word, so
				// "в пасть волка" resolves `maw` (name_format `. @of_wolf`) and
				// consumes both tokens instead of leaving "волка" as leftover.
				if obj, n := m.matchPhraseAt(objIdx, of); obj != nil {
					m.consume(pos, objIdx+n-1)
					word := strings.Join(m.tokens[objIdx:objIdx+n], " ")
					return slotFill{filled: true, objID: obj.ID, tokenWord: word}, true
				}
				word := m.tokens[objIdx]
				if obj := m.resolveObject(word); obj != nil && classFits(m.st, obj, of) {
					m.consume(pos, objIdx)
					return slotFill{filled: true, objID: obj.ID, tokenWord: word}, true
				}
			}
		}
	}
	return slotFill{}, false
}

// roleClass returns the `.of` class object id a role leaf filters its object by,
// or "" for no filter. The author writes it as a bare reference to the class
// object (`.of: surface`), which the parser stores as a ref; accept both a ref
// (use its id) and a plain string, so the class filter is honoured.
func (m *roleTokenizer) roleClass(leaf *model.Object) string {
	if v, ok := m.st.Lookup(leaf, "of"); ok {
		switch v.Kind {
		case model.KindString:
			return v.Str
		case model.KindRef:
			return v.Ref
		}
	}
	return ""
}

// leafRoles expands a role into its leaf roles: a leaf (no `.roles`) is itself;
// a combined role (with `.roles`) is recursively expanded into its leaves.
func (m *roleTokenizer) leafRoles(roleID string) []string {
	return expandLeafRoles(m.st, roleID)
}

func expandLeafRoles(st *model.State, roleID string) []string {
	role := st.Get(roleID)
	if role == nil {
		return nil
	}
	if refs := listRefs(st, role, "roles"); len(refs) > 0 {
		var out []string
		for _, leaf := range refs {
			out = append(out, expandLeafRoles(st, leaf)...)
		}
		return out
	}
	return []string{roleID}
}

// findMarker returns the index at which an unused marker sequence begins, or -1
// if none is available.
func (m *roleTokenizer) findMarker(marker []string) int {
	if len(marker) == 0 {
		return -1
	}
outer:
	for i := 0; i+len(marker) <= len(m.tokens); i++ {
		for k := 0; k < len(marker); k++ {
			if m.used[i+k] || !wordSame(m.tokens[i+k], marker[k]) {
				continue outer
			}
		}
		return i
	}
	return -1
}

// nextFitting returns the first unused token (or multiword name phrase) that
// resolves to an object of the given class (`of`, or any object when empty), its
// start index, whether it was a multiword phrase, and its length. A multiword
// `name_format` phrase is tried before a single word at each position. Returns
// nil/-1 when nothing fits.
func (m *roleTokenizer) nextFitting(of string) (*model.Object, int, bool, int) {
	for i := range m.tokens {
		if m.used[i] {
			continue
		}
		if obj, n := m.matchPhraseAt(i, of); obj != nil {
			return obj, i, true, n
		}
		if obj := m.resolveObject(m.tokens[i]); obj != nil && classFits(m.st, obj, of) {
			return obj, i, false, 1
		}
	}
	return nil, -1, false, 0
}

// matchPhraseAt tries to match a multiword `name_format` phrase (two or more
// parts) against a run of consecutive unused tokens beginning at idx, returning
// the object (of the given class) and the number of tokens its phrase spans. The
// longest matching phrase wins. A phrase part is matched against a token via the
// same per-word address check as a single noun (name plus `name_*` case forms).
//
// Parts referenced by an object's own `name_format` are the object's declared
// phrase, so they are matched even if they are non-addressable helpers elsewhere;
// only the head object itself (the phrase owner) must be addressable (not in
// `noname`). Returns nil when no multiword object fits.
func (m *roleTokenizer) matchPhraseAt(idx int, of string) (*model.Object, int) {
	var best *model.Object
	bestLen := 0
	for _, o := range m.st.Objects() {
		if strings.HasPrefix(o.ID, "*") {
			continue
		}
		if m.noname[o.ID] {
			continue
		}
		parts := m.phraseParts(o)
		if len(parts) < 2 || idx+len(parts) > len(m.tokens) {
			continue
		}
		unused := true
		for k := 0; k < len(parts); k++ {
			if m.used[idx+k] {
				unused = false
				break
			}
		}
		if !unused {
			continue
		}
		ok := true
		for k, part := range parts {
			// A phrase part matches its own name/case forms or one of its syn
			// synonyms, so a head "пасть" is also addressable through its
			// synonym "рот" inside the phrase, mirroring the single-word path.
			if !phrasePartNamed(m.st, part, m.tokens[idx+k]) {
				ok = false
				break
			}
		}
		if ok && classFits(m.st, o, of) && len(parts) > bestLen {
			best = o
			bestLen = len(parts)
		}
	}
	return best, bestLen
}

// phrasePartNamed reports whether a phrase part object matches a single token:
// by its own `name`/`name_*` case forms or by one of its `syn` synonyms. This
// mirrors the single-word `resolveObject` path but restricted to the specific
// part, so a head noun with a `.syn` (e.g. `пасть` ↔ `рот`) is addressable both
// ways inside a multiword phrase.
func phrasePartNamed(st *model.State, part *model.Object, word string) bool {
	return objectNamed(st, part, word) || synMatches(st, part, word)
}

// phraseParts returns the objects whose single-word names form o's addressable
// name phrase, in order, as declared by o's `.name_format`. A self-reference
// (`.`) resolves to o itself; a referenced helper object resolves to that
// object. Returns nil when o has no `.name_format` (such an object is matched by
// the single-word path).
func (m *roleTokenizer) phraseParts(o *model.Object) []*model.Object {
	refs := listRefs(m.st, o, "name_format")
	if len(refs) == 0 {
		return nil
	}
	parts := make([]*model.Object, 0, len(refs))
	for _, id := range refs {
		if id == o.ID {
			parts = append(parts, o)
			continue
		}
		ref := m.st.Get(id)
		if ref == nil {
			return nil
		}
		parts = append(parts, ref)
	}
	return parts
}

// resolveObject returns the object whose `syn` synonyms or `name` matches word,
// or nil. A `syn` match takes priority over a `name` match: a helper word that is
// referenced by another object's `.syn` (e.g. `.syn: @mouth` where `mouth: .name:
// рот`) is itself not directly addressable — the word resolves to the owner of
// the `syn` instead, so "рот"/"рта" address the owner and its declinable forms.
// Objects referenced by some `.name_format`/`.template` are likewise not
// addressable by their own name (the descriptor word is only a lexeme; the head
// noun's self-reference keeps the owner addressable).
//
// Singleton bases (ids with a leading `*`, e.g. `*player`) are never resolved by
// name: they are non-addressable scaffolding that carries the shared name / case
// forms (`name_*`) and behaviour (`describe`, ...) for their single inheritor.
// A command like "осмотреть себя" must resolve to the inheritor (`player`),
// whose author overrides (`.desc`, `.describe`, ...) then take effect — not to
// the base `*player`, whose own `.desc` is undefined. Skipping the base is safe
// because the inheritor inherits every name field, so it matches whenever the
// base would.
func (m *roleTokenizer) resolveObject(word string) *model.Object {
	return resolveObjectByWord(m.st, word, m.noname)
}

// resolveObjectByWord returns the addressable object whose `syn` synonyms or
// `name` matches word, or nil. It shares resolveObject's semantics so the
// verb/argument fallback path in Step can decide whether a leftover noun is a
// known object (→ the `bad_noun_role` hook) or a genuinely unknown one (→
// `unknown_noun`). noname carries the helper-object ids (nonAddressableIDs).
func resolveObjectByWord(st *model.State, word string, noname map[string]bool) *model.Object {
	for _, o := range st.Objects() {
		if strings.HasPrefix(o.ID, "*") {
			continue
		}
		if synMatches(st, o, word) {
			return o
		}
	}
	for _, o := range st.Objects() {
		if strings.HasPrefix(o.ID, "*") {
			continue
		}
		// Helper words referenced by some object's `.name_format`/`.template`
		// are not addressable by their own name — only the object owning the
		// reference chain is.
		if noname[o.ID] {
			continue
		}
		if objectNamed(st, o, word) {
			return o
		}
	}
	return nil
}

// nonAddressableIDs returns the set of helper-object ids that may not be
// addressed by their own `name`: any object referenced (as a non-self reference)
// by another object's `.name_format` or `.template`. A self-reference — the head
// noun referencing the object it belongs to (`.name_format: @gray, .` or the
// older `@headNoun`) — keeps that object addressable and is excluded.
func nonAddressableIDs(st *model.State) map[string]bool {
	set := make(map[string]bool)
	for _, o := range st.Objects() {
		for _, field := range []string{"name_format", "template"} {
			for _, ref := range listRefs(st, o, field) {
				if ref != o.ID {
					set[ref] = true
				}
			}
		}
	}
	return set
}

// consume marks the token range [a, b] as used.
func (m *roleTokenizer) consume(a, b int) {
	for i := a; i <= b; i++ {
		m.used[i] = true
	}
}

// classFits reports whether obj inherits classOf (empty means any class fits).
func classFits(st *model.State, obj *model.Object, classOf string) bool {
	return classOf == "" || isDescendant(st, obj, classOf)
}

// listRefs normalizes a "single reference or array of references" field into a
// list of object ids (architecture-stdlib.md §5's uniform list convention).
func listRefs(st *model.State, o *model.Object, field string) []string {
	v, ok := st.Lookup(o, field)
	if !ok {
		return nil
	}
	return asRefs(v)
}

// listStrings normalizes a "single string or array of strings" field into a
// list.
func listStrings(st *model.State, o *model.Object, field string) []string {
	v, ok := st.Lookup(o, field)
	if !ok {
		return nil
	}
	return asStrings(v)
}

// unknownNounWord picks the token to report as an unknown subject from the
// leftover tokens of a command. The first leftover token is normally the right
// answer, except when it is a role marker (a preposition like "в"/"на"/"из"):
// a marker that preceded an unresolvable noun stays left over itself, and we do
// not want to report a preposition as the unknown item — we want the noun that
// followed it. So collect the verb's marker words and skip them.
func unknownNounWord(st *model.State, verb *model.Object, leftover []string) string {
	if len(leftover) == 0 {
		return ""
	}
	markers := verbMarkers(st, verb)
	for _, w := range leftover {
		if !isMarker(markers, w) {
			return w
		}
	}
	return leftover[0]
}

// verbMarkers returns the set of marker words ("в", "на", "из", ...) declared by
// any leaf role of the verb's `.template`. A marker here is treated as a
// preposition, never as an object the player could mean.
func verbMarkers(st *model.State, verb *model.Object) map[string]bool {
	m := map[string]bool{}
	for _, roleID := range listRefs(st, verb, "template") {
		for _, leafID := range expandLeafRoles(st, roleID) {
			leaf := st.Get(leafID)
			if leaf == nil {
				continue
			}
			for _, n := range listStrings(st, leaf, "names") {
				m[foldYo(strings.ToLower(n))] = true
			}
		}
	}
	return m
}

// isMarker reports whether a leftover word is one of the marker (preposition)
// words.
func isMarker(markers map[string]bool, w string) bool {
	return markers[foldYo(strings.ToLower(w))]
}

// asRefs maps a value to a list of object ids. Per the uniform list convention
// (§5) an element may be either a reference (KindRef, e.g. `@role_what`) or a
// plain string id (e.g. `.roles: role_from_surface_1, role_from_surface_2`); both
// yield their own id string.
func asRefs(v *model.Value) []string {
	switch v.Kind {
	case model.KindRef:
		return []string{v.Ref}
	case model.KindString:
		return []string{v.Str}
	case model.KindArray:
		var out []string
		for _, e := range v.Array {
			if e.Kind == model.KindRef {
				out = append(out, e.Ref)
			} else if e.Kind == model.KindString {
				out = append(out, e.Str)
			}
		}
		return out
	default:
		return nil
	}
}

// visibleSet returns the set of object ids present in a `.visibles` collection
// value, and whether it holds at least one id. The value may be a single ref, an
// array of refs, or — robust to a mis-shaped `build_visibles` — a nested array
// of refs; all refs are collected recursively. An empty or `none` value yields
// an empty set and `populated == false`.
func visibleSet(v *model.Value) (set map[string]bool, populated bool) {
	set = make(map[string]bool)
	var walk func(*model.Value)
	walk = func(x *model.Value) {
		if x == nil {
			return
		}
		switch x.Kind {
		case model.KindRef:
			set[x.Ref] = true
		case model.KindArray:
			for _, e := range x.Array {
				walk(e)
			}
		}
	}
	walk(v)
	return set, len(set) > 0
}

// notVisibleArg returns the first resolved role argument that is absent from the
// game's `.visibles` list, or nil when every argument is visible. The gate is
// active only when the game has populated a non-empty `.visibles`: an empty or
// absent list means the author has not established visibility yet (the first
// turn before any `build_visibles`), so nothing is enforced. See
// architecture-stdlib.md §8.10.
func notVisibleArg(st *model.State, args []*model.Value) *model.Value {
	game := GameObject(st)
	if game == nil {
		return nil
	}
	v, ok := st.Lookup(game, "visibles")
	if !ok {
		return nil
	}
	visible, populated := visibleSet(v)
	if !populated {
		return nil
	}
	for _, arg := range args {
		if arg == nil || arg.Kind != model.KindRef {
			continue
		}
		if !visible[arg.Ref] {
			return arg
		}
	}
	return nil
}

// verbHandlesNotVisible reports whether a verb opts out of the visibility gate
// via its `.handle_not_visible: true` field — used by verbs that intentionally
// address objects the player cannot currently see (none currently in the
// stdlib, but the mechanism is reserved).
func verbHandlesNotVisible(st *model.State, verb *model.Object) bool {
	v, ok := st.Lookup(verb, "handle_not_visible")
	return ok && v.Kind == model.KindBool && v.Bool
}

// notReachableArg returns the first resolved role argument that is visible but
// absent from the game's `.reachables` set — i.e. something in the room that is
// seen but cannot be physically reached (the distant sky, an abstract topic) —
// or nil when every argument is reachable. Roles that declare `.omnireach: true`
// (or a leaf role that does) are exempt: such a verb (e.g. `look`) may address
// an object the player cannot reach. The gate is active only when the game has
// populated a non-empty `.reachables` (built alongside `visibles` by
// `*game.build_reachables`); an empty or absent list disables it. See
// architecture-stdlib.md §8.10.
func notReachableArg(st *model.State, verb *model.Object, args []*model.Value) *model.Value {
	game := GameObject(st)
	if game == nil {
		return nil
	}
	v, ok := st.Lookup(game, "reachables")
	if !ok {
		return nil
	}
	reach, populated := visibleSet(v)
	if !populated {
		return nil
	}
	roles := listRefs(st, verb, "template")
	for i, arg := range args {
		if arg == nil || arg.Kind != model.KindRef {
			continue
		}
		if reach[arg.Ref] {
			continue
		}
		// An omnireach role may address a not-reachable object.
		if i < len(roles) && roleOmnireach(st, roles[i]) {
			continue
		}
		return arg
	}
	return nil
}

// roleOmnireach reports whether a role (or any of its leaf roles) declares
// `.omnireach: true`, exempting that role's argument from the reachability gate.
func roleOmnireach(st *model.State, roleID string) bool {
	for _, leaf := range expandLeafRoles(st, roleID) {
		role := st.Get(leaf)
		if role == nil {
			continue
		}
		if v, ok := st.Lookup(role, "omnireach"); ok && v.Kind == model.KindBool && v.Bool {
			return true
		}
	}
	return false
}

// asStrings maps a value to a list of strings.
func asStrings(v *model.Value) []string {
	switch v.Kind {
	case model.KindString:
		return []string{v.Str}
	case model.KindArray:
		var out []string
		for _, e := range v.Array {
			if e.Kind == model.KindString {
				out = append(out, e.Str)
			}
		}
		return out
	default:
		return nil
	}
}
