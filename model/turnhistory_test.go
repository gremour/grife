package model_test

import (
	"testing"

	"github.com/gremour/grife/model"
	"github.com/gremour/grife/serializer"
)

// TestTurnHistoryCapped checks that Push keeps the newest snapshots and evicts
// the oldest once past the limit, and that Undo's transient-slot semantics do
// not resurrect evicted snapshots.
func TestTurnHistoryCapped(t *testing.T) {
	h := model.NewTurnHistory(3)
	// 5 pushes into a cap of 3: "a","b" are evicted, ["c","d","e"] remain.
	for i := 0; i < 5; i++ {
		h.Push([]byte{byte('a' + i)})
	}
	// The first undo discards the transient top "e" and restores the previous
	// turn "d" — "a","b" are beyond the cap and can never come back.
	snap, ok := h.Undo()
	if !ok || string(snap) != "d" {
		t.Fatalf("first Undo = %q, %v; want d, true", snap, ok)
	}
	// Only "c" remains, which is a single snapshot: no room for a further
	// transient slot, so there is nothing more to undo.
	if _, ok := h.Undo(); ok {
		t.Fatal("expected no-op once only an evicted history remains")
	}
}

// TestTurnHistoryCanUndo checks that a successful undo needs both the fresh
// pre-undo snapshot and a prior one to roll back to.
func TestTurnHistoryCanUndo(t *testing.T) {
	h := model.NewTurnHistory(5)
	if h.CanUndo() {
		t.Fatal("empty history must not be undoable")
	}
	h.Push([]byte("s0"))
	if h.CanUndo() {
		t.Fatal("a single snapshot (only the pre-undo one) must not be undoable")
	}
	h.Push([]byte("s1"))
	if !h.CanUndo() {
		t.Fatal("two snapshots must be undoable")
	}
	// Undo discards the fresh top and restores the prior one.
	snap, ok := h.Undo()
	if !ok || string(snap) != "s0" {
		t.Fatalf("Undo = %q, %v; want s0, true", snap, ok)
	}
	if h.CanUndo() {
		t.Fatal("history drained by the undo must not be undoable again")
	}
}

// TestTurnHistoryRoundTrips checks that the turn history is a first-class
// serialized part of the state: a full Marshal/Unmarshal round trip preserves
// both the retention limit and the snapshot stack, so saving and reloading a
// session keeps what can still be undone.
func TestTurnHistoryRoundTrips(t *testing.T) {
	st := model.NewState()
	st.Add(model.NewObject("room", nil))
	st.History = model.NewTurnHistory(5)
	st.History.Push([]byte("snapshot1"))
	st.History.Push([]byte("snapshot2"))

	wire, err := serializer.Marshal(st)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	rt, err := serializer.Unmarshal(wire)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rt.History == nil {
		t.Fatal("turn history was dropped by the serializer")
	}
	if rt.History.Limit != 5 {
		t.Fatalf("round-tripped Limit = %d, want 5", rt.History.Limit)
	}
	if len(rt.History.Stack) != 2 || string(rt.History.Stack[0]) != "snapshot1" || string(rt.History.Stack[1]) != "snapshot2" {
		t.Fatalf("round-tripped Stack = %q, want [snapshot1 snapshot2]", rt.History.Stack)
	}
}