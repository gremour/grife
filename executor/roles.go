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
	// Step routes these to the `unknown_noun` hook.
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
// the remaining tokens. A marked leaf prefers an explicit marker; if the marker
// is absent, a bare token that satisfies the leaf's `.of` class fills it (and
// the marker is inferred). A bare leaf (no marker) simply takes the first
// remaining object token.
func (m *roleTokenizer) fillRole(roleID string) slotFill {
	for _, leafID := range m.leafRoles(roleID) {
		leaf := m.st.Get(leafID)
		if leaf == nil {
			continue
		}
		names := listStrings(m.st, leaf, "names")
		// `.of` names the class the role's object must belong to. The author
		// writes it as a bare reference to the class object (`.of: surface`),
		// which the parser stores as a ref; accept both a ref (use its id) and a
		// plain string, so the class filter is honoured.
		of := ""
		if v, ok := m.st.Lookup(leaf, "of"); ok {
			switch v.Kind {
			case model.KindString:
				of = v.Str
			case model.KindRef:
				of = v.Ref
			}
		}

		if len(names) > 0 {
			// Prefer an explicit marker sequence in the input.
			if pos := m.findMarker(names); pos >= 0 {
				objIdx := pos + len(names)
				if objIdx < len(m.tokens) && !m.used[objIdx] {
					word := m.tokens[objIdx]
					if obj := m.resolveObject(word); obj != nil && classFits(m.st, obj, of) {
						m.consume(pos, objIdx)
						return slotFill{filled: true, objID: obj.ID, tokenWord: word}
					}
				}
			}
		}

		// Fallback: fill with a bare token that fits `.of`. For a marked role
		// this means the marker was forgotten, so we record it for the echo.
		if obj, idx := m.nextFitting(of); obj != nil {
			m.consume(idx, idx)
			inf := len(names) > 0
			marker := ""
			if inf {
				marker = strings.Join(names, " ")
			}
			return slotFill{filled: true, objID: obj.ID, tokenWord: m.tokens[idx], inferredMarker: inf, marker: marker}
		}
	}
	return slotFill{}
}

// leafRoles expands a role into its leaf roles: a leaf (no `.roles`) is itself;
// a combined role (with `.roles`) is recursively expanded into its leaves.
func (m *roleTokenizer) leafRoles(roleID string) []string {
	role := m.st.Get(roleID)
	if role == nil {
		return nil
	}
	if refs := listRefs(m.st, role, "roles"); len(refs) > 0 {
		var out []string
		for _, leaf := range refs {
			out = append(out, m.leafRoles(leaf)...)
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

// nextFitting returns the first unused token that resolves to an object of the
// given class (`of`, or any object when empty) and its index, or nil/-1.
func (m *roleTokenizer) nextFitting(of string) (*model.Object, int) {
	for i, t := range m.tokens {
		if m.used[i] {
			continue
		}
		obj := m.resolveObject(t)
		if obj == nil {
			continue
		}
		if classFits(m.st, obj, of) {
			return obj, i
		}
	}
	return nil, -1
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
	for _, o := range m.st.Objects() {
		if strings.HasPrefix(o.ID, "*") {
			continue
		}
		if synMatches(m.st, o, word) {
			return o
		}
	}
	for _, o := range m.st.Objects() {
		if strings.HasPrefix(o.ID, "*") {
			continue
		}
		// Helper words referenced by some object's `.name_format`/`.template`
		// are not addressable by their own name — only the object owning the
		// reference chain is.
		if m.noname[o.ID] {
			continue
		}
		if objectNamed(m.st, o, word) {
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
