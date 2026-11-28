package pmap

import (
	"cmp"
	"iter"
)

// Set is an immutable set with key order and equality defined by cmp.Compare.
// The zero value is empty.
// With, Without, Has, Rank, Count and At take at most logarithmic time.
type Set[K cmp.Ordered] struct {
	m Map[K, struct{}]
}

// Len returns the number of keys.
func (s Set[K]) Len() int { return s.m.Len() }

// Has reports whether s holds key.
func (s Set[K]) Has(key K) bool { return s.m.Has(key) }

// With returns s with key.
func (s Set[K]) With(key K) Set[K] { return Set[K]{s.m.With(key, struct{}{})} }

// Without returns s without key; s itself when key is absent.
func (s Set[K]) Without(key K) Set[K] { return Set[K]{s.m.Without(key)} }

// After yields the keys strictly greater than key in ascending order.
func (s Set[K]) After(key K) iter.Seq[K] { return keys(s.m.After(key)) }

// Before yields the keys strictly less than key in descending order.
func (s Set[K]) Before(key K) iter.Seq[K] { return keys(s.m.Before(key)) }

// All yields every key in ascending order.
func (s Set[K]) All() iter.Seq[K] { return keys(s.m.All()) }

// Backward yields every key in descending order.
func (s Set[K]) Backward() iter.Seq[K] { return keys(s.m.Backward()) }

// Rank returns the number of keys strictly less than key, whether or not key
// is present.
func (s Set[K]) Rank(key K) int { return s.m.Rank(key) }

// Count returns the number of keys in [lo, hi).
func (s Set[K]) Count(lo, hi K) int {
	if cmp.Compare(hi, lo) <= 0 {
		return 0
	}
	return s.m.Rank(hi) - s.m.Rank(lo)
}

// At returns the key of index i in ascending order. It panics unless
// 0 ≤ i < Len.
func (s Set[K]) At(i int) K {
	k, _ := s.m.At(i)
	return k
}

// SetBuilder accumulates edits to a Set. The zero value is ready to use.
// Like a Builder, it must not be copied after first use and requires
// exclusive access.
type SetBuilder[K cmp.Ordered] struct{ b Builder[K, struct{}] }

// NewSetBuilder returns a SetBuilder that starts from base.
func NewSetBuilder[K cmp.Ordered](base Set[K]) *SetBuilder[K] {
	return &SetBuilder[K]{b: Builder[K, struct{}]{root: base.m.root}}
}

// Add adds key.
func (b *SetBuilder[K]) Add(key K) { b.b.Set(key, struct{}{}) }

// Delete removes key and reports whether it was there.
func (b *SetBuilder[K]) Delete(key K) bool { return b.b.Delete(key) }

// Has reports whether the builder holds key.
func (b *SetBuilder[K]) Has(key K) bool { return b.b.Has(key) }

// All yields the current keys in ascending order. Each traversal starts from
// the current state. Keep the builder unchanged until the traversal returns.
func (b *SetBuilder[K]) All() iter.Seq[K] { return b.b.Keys() }

// Keys yields the same sequence as All.
func (b *SetBuilder[K]) Keys() iter.Seq[K] { return b.All() }

// After yields the current keys strictly greater than key in ascending order.
// Its traversal follows the same rules as All.
func (b *SetBuilder[K]) After(key K) iter.Seq[K] { return keys(b.b.After(key)) }

// Before yields the current keys strictly less than key in descending order.
// Its traversal follows the same rules as All.
func (b *SetBuilder[K]) Before(key K) iter.Seq[K] { return keys(b.b.Before(key)) }

// Backward yields the current keys in descending order. Its traversal follows
// the same rules as All.
func (b *SetBuilder[K]) Backward() iter.Seq[K] { return keys(b.b.Backward()) }

// Len returns the number of keys.
func (b *SetBuilder[K]) Len() int { return b.b.Len() }

// Set returns the keys as an immutable Set; later changes do not alter it.
func (b *SetBuilder[K]) Set() Set[K] { return Set[K]{b.b.Map()} }

// DiffSets yields, in ascending order, the keys in exactly one of a and b.
func DiffSets[K cmp.Ordered](a, b Set[K]) iter.Seq[K] {
	return Diff(a.m, b.m, sameMember)
}

// Equal reports whether a and b contain the same keys, skipping shared nodes.
func Equal[K cmp.Ordered](a, b Set[K]) bool {
	return MapEqual(a.m, b.m, sameMember)
}

func sameMember(struct{}, struct{}) bool { return true }
