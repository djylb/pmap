package pmap

import "testing"

// A zero Builder changes the nodes it makes in place, as NewBuilder's does.
func TestZeroBuilderOwnsItsNodes(t *testing.T) {
	var b Builder[int64, int]
	b.Set(1, 1)
	first := b.root
	b.Set(2, 2)
	if b.root != first {
		t.Fatal("zero Builder copied a node it made itself")
	}
	m := b.Map()
	b.Set(3, 3)
	if _, ok := m.Get(3); ok || m.Len() != 2 {
		t.Fatal("change after Map altered the returned Map")
	}
}

func TestUnchangedBuilderPublish(t *testing.T) {
	base := (Map[int, string]{}).With(7, "seven")
	b := NewBuilder(base)
	if got := b.Map(); got.root != base.root {
		t.Fatal("publishing an unchanged Builder copied the root")
	}
	b.Set(7, "other")
	next := b.Map()
	if got := b.Map(); got.root != next.root {
		t.Fatal("publishing twice copied the root")
	}
	b.Set(8, "eight")
	if next.Has(8) {
		t.Fatal("editing after repeated publication changed the snapshot")
	}
}
